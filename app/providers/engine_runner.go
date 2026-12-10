package providers

import (
	"context"
	"time"

	"streamly/app/facades"
	"streamly/app/platform"
	"streamly/app/services"
	"streamly/internal/obs"
)

// EngineRunner starts Streamly's background machinery with the HTTP server:
// capability detection, reconciliation, heartbeats and the realtime hub.
// Artisan commands never run it.
type EngineRunner struct {
	ctx    context.Context
	cancel context.CancelFunc
}

func (r *EngineRunner) Signature() string { return "streamly:engine" }
func (r *EngineRunner) ShouldRun() bool   { return true }

func (r *EngineRunner) Run() error {
	r.ctx, r.cancel = context.WithCancel(context.Background())
	p := platform.Get()
	bs := services.Broadcasts()

	if _, err := services.EnsureLocalServer(r.ctx); err != nil {
		p.Logger.Error("register local server", "error", err)
	}
	bs.Reconcile(true)

	// Database probe: the API guard turns requests away immediately while
	// the database file is unusable (disk full, permissions, wrong DB_KEY),
	// instead of letting every request fail on the session store.
	go func() {
		t := time.NewTicker(2 * time.Second)
		defer t.Stop()
		for {
			_, err := facades.Orm().Query().Exec("SELECT 1")
			if up := err == nil; up != obs.DependencyUp("database") {
				if up {
					p.Logger.Info("database usable again")
				} else {
					p.Logger.Error("database unusable: API answers 503 until it recovers", "error", err)
				}
				obs.SetDependency("database", up)
			}
			select {
			case <-t.C:
			case <-r.ctx.Done():
				return
			}
		}
	}()

	services.ApplyMailSettings()
	go services.RunTelegramBot(r.ctx)

	go func() {
		reconcile := time.NewTicker(30 * time.Second)
		heartbeat := time.NewTicker(5 * time.Second)
		schedules := time.NewTicker(5 * time.Second)
		offline := time.NewTicker(15 * time.Second)
		prune := time.NewTicker(time.Hour)
		accounts := time.NewTicker(time.Minute)
		defer accounts.Stop()
		defer reconcile.Stop()
		defer heartbeat.Stop()
		defer schedules.Stop()
		defer offline.Stop()
		defer prune.Stop()
		// Each iteration goes through obs.Track: its health shows on /metrics
		// and a panic in one job is logged instead of stopping the loop.
		job := func(name string, fn func()) { obs.Track(name, p.Logger, fn) }
		job("heartbeat", func() { services.Heartbeat() })
		for {
			select {
			case <-reconcile.C:
				job("reconcile", func() { bs.Reconcile(false) })
			case <-heartbeat.C:
				job("heartbeat", func() { services.Heartbeat() })
			case <-schedules.C:
				job("schedules", services.Schedules().Tick)
			case <-offline.C:
				job("offline_check", services.Notify().CheckOfflineServers)
			case <-prune.C:
				job("prune", services.PruneHeartbeats)
			case <-accounts.C:
				job("accounts", services.EnforceAccounts)
			case <-r.ctx.Done():
				return
			}
		}
	}()
	return p.Hub.Run(r.ctx)
}

func (r *EngineRunner) Shutdown() error {
	obs.SetDraining()
	log := platform.Get().Logger
	t0 := time.Now()
	log.Info("shutdown: stopping local runs")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	services.Broadcasts().Shutdown(ctx)
	log.Info("shutdown: runs stopped", "took", time.Since(t0).String())
	services.MarkLocalServerOffline()
	if r.cancel != nil {
		r.cancel()
	}
	return nil
}
