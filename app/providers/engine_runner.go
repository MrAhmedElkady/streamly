package providers

import (
	"context"
	"time"

	"streamly/app/platform"
	"streamly/app/services"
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

	go func() {
		reconcile := time.NewTicker(30 * time.Second)
		heartbeat := time.NewTicker(5 * time.Second)
		schedules := time.NewTicker(5 * time.Second)
		offline := time.NewTicker(15 * time.Second)
		prune := time.NewTicker(time.Hour)
		defer reconcile.Stop()
		defer heartbeat.Stop()
		defer schedules.Stop()
		defer offline.Stop()
		defer prune.Stop()
		services.Heartbeat()
		for {
			select {
			case <-reconcile.C:
				bs.Reconcile(false)
			case <-heartbeat.C:
				services.Heartbeat()
			case <-schedules.C:
				services.Schedules().Tick()
			case <-offline.C:
				services.Notify().CheckOfflineServers()
			case <-prune.C:
				services.PruneHeartbeats()
			case <-r.ctx.Done():
				return
			}
		}
	}()
	return p.Hub.Run(r.ctx)
}

func (r *EngineRunner) Shutdown() error {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	services.Broadcasts().Shutdown(ctx)
	services.MarkLocalServerOffline()
	if r.cancel != nil {
		r.cancel()
	}
	return nil
}
