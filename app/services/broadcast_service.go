package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/goravel/framework/contracts/database/orm"
	"github.com/goravel/framework/support/carbon"
	"github.com/spf13/cast"

	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/platform"
	"streamly/internal/broadcast"
	"streamly/internal/ffmpeg"
	"streamly/internal/node"
	"streamly/internal/overlay"
	"streamly/internal/process"
	"streamly/internal/sqlitedb"
)

// BroadcastInput is the create/update payload.
type BroadcastInput struct {
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	EncodingProfileID string   `json:"encoding_profile_id"`
	PrimarySourceID   string   `json:"primary_source_id"`
	FallbackSourceIDs []string `json:"fallback_source_ids"`
	DestinationIDs    []string `json:"destination_ids"`
	// DestinationProfiles optionally overrides the output profile per destination.
	DestinationProfiles map[string]string      `json:"destination_profiles"`
	OutputStrategy      string                 `json:"output_strategy"`
	RecoveryPolicy      *models.RecoveryPolicy `json:"recovery_policy"`
	OverlayTemplateID   *string                `json:"overlay_template_id"`
	ServerID            *string                `json:"server_id"` // nil = this server
	// Account the broadcast is saved for: every referenced source,
	// destination and overlay must be theirs. Unset = system (all).
	Account Account `json:"-"`
}

func (in *BroadcastInput) account() Account {
	if in.Account.UserID == "" {
		return SystemAccount
	}
	return in.Account
}

// BroadcastService owns the broadcast lifecycle on this node. It is also the
// engine's Hooks implementation, so every FFmpeg event lands here.
type BroadcastService struct {
	p       *platform.Platform
	sources *SourceService
	dests   *DestinationService
	audit   *AuditService

	mu         sync.Mutex
	recovery   map[string]*time.Timer // broadcastID → pending recovery restart
	restarting map[string]bool        // broadcastID → start again after the stop completes
	stats      map[string]*statBucket // runID → current 10s bucket
	logBudget  map[string]*logBudget  // runID → persisted-log rate limit

	shuttingDown atomic.Bool
	overlays     map[string]*runOverlay // runID → compiled overlay (for live text)
	snapshots    map[string]runSnapshot // sourceID → frame written by a local run
	// sourceID → the agent run holding its connection (Studio previews)
	remoteSources map[string]remoteSource
	stopReasons   map[string]string // broadcastID → end reason for the next requested stop
}

// SetStopReason records why the next requested stop happens (e.g. schedule_end).
func (s *BroadcastService) SetStopReason(broadcastID, reason string) {
	s.mu.Lock()
	s.stopReasons[broadcastID] = reason
	s.mu.Unlock()
}

// runOverlay is the compiled overlay of a running broadcast.
type runOverlay struct {
	runID       string
	serverID    string
	broadcastID string
	dir         string
	live        map[string]string // key → text file
	labels      map[string]string // key → label shown in the UI

	// For applying saved changes on air (local runs compiled in Static mode).
	mu         sync.Mutex
	templateID string
	static     []overlay.StaticLayer
	signature  string
	height     int
	fps        int
	start      time.Time
	rev        int
}

// overlayManifest is runOverlay on disk (live.json), so a run that survives
// a control-plane restart keeps its live controls.
type overlayManifest struct {
	RunID       string                `json:"run_id"`
	BroadcastID string                `json:"broadcast_id"`
	ServerID    string                `json:"server_id"`
	Live        map[string]string     `json:"live"`
	Labels      map[string]string     `json:"labels"`
	TemplateID  string                `json:"template_id"`
	Static      []overlay.StaticLayer `json:"static"`
	Signature   string                `json:"signature"`
	Height      int                   `json:"height"`
	FPS         int                   `json:"fps"`
	Start       time.Time             `json:"start"`
	Rev         int                   `json:"rev"`
}

func (o *runOverlay) manifest() overlayManifest {
	return overlayManifest{RunID: o.runID, BroadcastID: o.broadcastID, ServerID: o.serverID, Live: o.live, Labels: o.labels,
		TemplateID: o.templateID, Static: o.static, Signature: o.signature, Height: o.height, FPS: o.fps, Start: o.start, Rev: o.rev}
}

func (o *runOverlay) save() {
	if b, err := json.Marshal(o.manifest()); err == nil {
		_ = atomicWrite(filepath.Join(o.dir, "live.json"), string(b))
	}
}

type statBucket struct {
	bucket time.Time
	last   ffmpeg.Progress
}

type logBudget struct {
	second time.Time
	count  int
}

var (
	broadcastOnce     sync.Once
	broadcastInstance *BroadcastService
)

// Broadcasts returns the singleton and makes sure the engine exists.
func Broadcasts() *BroadcastService {
	broadcastOnce.Do(func() {
		p := platform.Get()
		s := &BroadcastService{
			p: p, sources: Sources(), dests: Destinations(), audit: NewAuditService(),
			recovery: map[string]*time.Timer{}, restarting: map[string]bool{},
			stats: map[string]*statBucket{}, logBudget: map[string]*logBudget{}, overlays: map[string]*runOverlay{}, snapshots: map[string]runSnapshot{}, remoteSources: map[string]remoteSource{},
			stopReasons: map[string]string{},
		}
		engine, err := broadcast.NewEngine(broadcast.Config{
			NodeID: LocalNodeID, FFmpegPath: p.FFmpegPath, LogDir: p.RunLogDir, StopGrace: p.StopGrace,
		}, s)
		if err != nil {
			panic(fmt.Errorf("create engine: %w", err))
		}
		p.SetEngine(engine)
		broadcastInstance = s
	})
	return broadcastInstance
}

func (s *BroadcastService) engine() *broadcast.Engine { return s.p.Engine() }

// ---------------------------------------------------------------- CRUD

func (s *BroadcastService) validate(in *BroadcastInput) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 {
		return fieldError("name", "Enter a name up to 120 characters.")
	}
	if len(in.Description) > 2000 {
		return fieldError("description", "Keep the description under 2000 characters.")
	}
	if in.OutputStrategy == "" {
		in.OutputStrategy = "auto"
	}
	if in.OutputStrategy != "auto" && in.OutputStrategy != "tee" && in.OutputStrategy != "fanout" {
		return fieldError("output_strategy", "Choose auto, tee or fan-out.")
	}
	q := facades.Orm().Query()
	if ok, _ := q.Model(&models.EncodingProfile{}).Where("id", in.EncodingProfileID).Exists(); !ok {
		return fieldError("encoding_profile_id", "Choose an encoding profile.")
	}
	if in.PrimarySourceID == "" {
		return fieldError("primary_source_id", "Choose a source.")
	}
	ids := append([]string{in.PrimarySourceID}, in.FallbackSourceIDs...)
	seen := map[string]bool{}
	for _, id := range ids {
		if seen[id] {
			return fieldError("fallback_source_ids", "A source can only be used once per broadcast.")
		}
		seen[id] = true
		if ok, _ := facades.Orm().Query().Model(&models.Source{}).Where("id", id).Exists(); !ok || !in.account().Owns("sources", id) {
			return fieldError("primary_source_id", "One of the chosen sources doesn't exist.")
		}
	}
	if len(in.FallbackSourceIDs) > 5 {
		return fieldError("fallback_source_ids", "Use at most 5 fallback sources.")
	}
	if len(in.DestinationIDs) == 0 {
		return fieldError("destination_ids", "Choose at least one destination.")
	}
	if len(in.DestinationIDs) > 20 {
		return fieldError("destination_ids", "Use at most 20 destinations.")
	}
	seen = map[string]bool{}
	for _, id := range in.DestinationIDs {
		if seen[id] {
			return fieldError("destination_ids", "A destination can only be used once per broadcast.")
		}
		seen[id] = true
		if ok, _ := facades.Orm().Query().Model(&models.Destination{}).Where("id", id).Exists(); !ok || !in.account().Owns("destinations", id) {
			return fieldError("destination_ids", "One of the chosen destinations doesn't exist.")
		}
	}
	for did, pid := range in.DestinationProfiles {
		if pid == "" {
			continue
		}
		if !seen[did] {
			return fieldError("destination_profiles", "Profile overrides must refer to chosen destinations.")
		}
		if ok, _ := facades.Orm().Query().Model(&models.EncodingProfile{}).Where("id", pid).Exists(); !ok {
			return fieldError("destination_profiles", "One of the chosen output profiles doesn't exist.")
		}
	}
	if len(in.DestinationProfiles) > 0 {
		groups := map[string]bool{in.EncodingProfileID: true}
		for _, pid := range in.DestinationProfiles {
			if pid != "" {
				groups[pid] = true
			}
		}
		if len(groups) > 3 {
			return fieldError("destination_profiles", "Use at most 3 different output profiles per broadcast; each one is a separate encoder.")
		}
	}
	if !in.account().All {
		in.ServerID = nil // customers run on the main server
	}
	if in.ServerID != nil && *in.ServerID != "" && *in.ServerID != s.p.LocalServerID() {
		if ok, _ := facades.Orm().Query().Model(&models.StreamingServer{}).Where("id", *in.ServerID).Where("kind", "remote").Exists(); !ok {
			return fieldError("server_id", "That server doesn't exist.")
		}
	} else {
		in.ServerID = nil
	}
	if in.OverlayTemplateID != nil && *in.OverlayTemplateID != "" {
		if ok, _ := facades.Orm().Query().Model(&models.OverlayTemplate{}).Where("id", *in.OverlayTemplateID).Exists(); !ok || !in.account().Owns("overlay_templates", *in.OverlayTemplateID) {
			return fieldError("overlay_template_id", "That overlay doesn't exist.")
		}
	} else {
		in.OverlayTemplateID = nil
	}
	if in.RecoveryPolicy != nil {
		rp := in.RecoveryPolicy
		if rp.MaxAttempts < 0 || rp.MaxAttempts > 1000 || rp.InitialBackoffSecs < 1 || rp.InitialBackoffSecs > 600 ||
			rp.MaxBackoffSecs < rp.InitialBackoffSecs || rp.MaxBackoffSecs > 3600 || rp.ResetAfterSecs < 0 || rp.ResetAfterSecs > 86400 {
			return fieldError("recovery_policy", "Recovery settings are out of range.")
		}
	}
	return nil
}

func (s *BroadcastService) Create(in BroadcastInput, userID string) (*models.Broadcast, error) {
	defaults := GetBroadcastDefaults()
	if in.EncodingProfileID == "" {
		in.EncodingProfileID = defaults.EncodingProfileID
	}
	if in.OutputStrategy == "" {
		in.OutputStrategy = defaults.OutputStrategy
	}
	if in.RecoveryPolicy == nil {
		in.RecoveryPolicy = &defaults.Recovery
	}
	if in.OverlayTemplateID == nil && defaults.OverlayTemplateID != "" && in.account().Owns("overlay_templates", defaults.OverlayTemplateID) {
		in.OverlayTemplateID = &defaults.OverlayTemplateID
	}
	if err := s.validate(&in); err != nil {
		return nil, err
	}
	if err := CheckCreate(userID, "broadcasts", 1); err != nil {
		return nil, err
	}
	policy := models.DefaultRecoveryPolicy()
	if in.RecoveryPolicy != nil {
		policy = *in.RecoveryPolicy
	}
	b := &models.Broadcast{
		Model: models.Model{ID: models.NewID()}, Name: in.Name, Description: in.Description, Status: string(broadcast.Draft),
		EncodingProfileID: in.EncodingProfileID, OutputStrategy: in.OutputStrategy, RecoveryPolicy: policy, CreatedBy: &userID, OwnerID: OwnerFor(userID),
		OverlayTemplateID: in.OverlayTemplateID, ServerID: in.ServerID,
	}
	err := facades.Orm().Transaction(func(tx orm.Query) error {
		if err := tx.Create(b); err != nil {
			return err
		}
		return s.replaceLinks(tx, b.ID, in)
	})
	if err != nil {
		return nil, err
	}
	s.publishStatus(b.ID, b.Status, nil)
	return s.Find(b.ID)
}

func (s *BroadcastService) Update(id string, in BroadcastInput) (*models.Broadcast, error) {
	if err := s.validate(&in); err != nil {
		return nil, err
	}
	err := facades.Orm().Transaction(func(tx orm.Query) error {
		var b models.Broadcast
		if err := tx.LockForUpdate().Where("id", id).First(&b); err != nil || b.ID == "" {
			return ErrNotFound
		}
		if broadcast.Status(b.Status).IsActive() {
			return &ConflictError{Message: "Stop the broadcast before changing its configuration."}
		}
		update := map[string]any{
			"name": in.Name, "description": in.Description, "encoding_profile_id": in.EncodingProfileID,
			"output_strategy": in.OutputStrategy, "overlay_template_id": in.OverlayTemplateID, "server_id": in.ServerID,
		}
		if in.RecoveryPolicy != nil {
			b.RecoveryPolicy = *in.RecoveryPolicy
			if _, err := tx.Model(&b).Select("recovery_policy").Update(&b); err != nil {
				return err
			}
		}
		if _, err := tx.Model(&models.Broadcast{}).Where("id", id).Update(update); err != nil {
			return err
		}
		return s.replaceLinks(tx, id, in)
	})
	if err != nil {
		return nil, err
	}
	return s.Find(id)
}

// AdjustInput changes what a broadcast airs without editing the rest of it.
// Nil fields stay as they are; an empty OverlayTemplateID removes the overlay.
type AdjustInput struct {
	EncodingProfileID *string `json:"encoding_profile_id"`
	PrimarySourceID   *string `json:"primary_source_id"`
	OverlayTemplateID *string `json:"overlay_template_id"`
	Account           Account `json:"-"`
}

func (in *AdjustInput) account() Account {
	if in.Account.UserID == "" {
		return SystemAccount
	}
	return in.Account
}

// Adjust applies quick changes from the Studio's on-air panel. A running
// broadcast is restarted so FFmpeg picks them up (a few seconds off air);
// a stopped one just keeps them for its next start. It reports whether a
// restart was started.
func (s *BroadcastService) Adjust(id string, in AdjustInput, userID string) (*models.Broadcast, bool, error) {
	if in.EncodingProfileID == nil && in.PrimarySourceID == nil && in.OverlayTemplateID == nil {
		return nil, false, fieldError("encoding_profile_id", "Nothing to change.")
	}
	q := facades.Orm().Query()
	if in.EncodingProfileID != nil {
		if ok, _ := q.Model(&models.EncodingProfile{}).Where("id", *in.EncodingProfileID).Exists(); !ok {
			return nil, false, fieldError("encoding_profile_id", "Choose an encoding profile.")
		}
	}
	if in.PrimarySourceID != nil {
		if ok, _ := facades.Orm().Query().Model(&models.Source{}).Where("id", *in.PrimarySourceID).Exists(); !ok || !in.account().Owns("sources", *in.PrimarySourceID) {
			return nil, false, fieldError("primary_source_id", "That source doesn't exist.")
		}
	}
	if in.OverlayTemplateID != nil && *in.OverlayTemplateID != "" {
		if ok, _ := facades.Orm().Query().Model(&models.OverlayTemplate{}).Where("id", *in.OverlayTemplateID).Exists(); !ok || !in.account().Owns("overlay_templates", *in.OverlayTemplateID) {
			return nil, false, fieldError("overlay_template_id", "That overlay doesn't exist.")
		}
	}
	var active bool
	changes := map[string]any{}
	err := facades.Orm().Transaction(func(tx orm.Query) error {
		var b models.Broadcast
		if err := tx.LockForUpdate().Where("id", id).First(&b); err != nil || b.ID == "" {
			return ErrNotFound
		}
		active = broadcast.Status(b.Status).IsActive()
		if b.Status == string(broadcast.Stopping) {
			return &ConflictError{Message: "The broadcast is stopping. Try again in a moment."}
		}
		update := map[string]any{}
		if in.EncodingProfileID != nil {
			update["encoding_profile_id"] = *in.EncodingProfileID
		}
		if in.OverlayTemplateID != nil {
			if *in.OverlayTemplateID == "" {
				update["overlay_template_id"] = nil
			} else {
				update["overlay_template_id"] = *in.OverlayTemplateID
			}
		}
		if len(update) > 0 {
			if _, err := tx.Model(&models.Broadcast{}).Where("id", id).Update(update); err != nil {
				return err
			}
		}
		for k, v := range update {
			changes[k] = v
		}
		if in.PrimarySourceID != nil {
			// The new source leaves the fallback list if it was on it.
			if _, err := tx.Exec(`DELETE FROM broadcast_sources WHERE broadcast_id = ? AND (role = 'primary' OR source_id = ?)`, id, *in.PrimarySourceID); err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO broadcast_sources (id, broadcast_id, source_id, role, priority) VALUES (?, ?, ?, 'primary', 0)`,
				models.NewID(), id, *in.PrimarySourceID); err != nil {
				return err
			}
			changes["primary_source_id"] = *in.PrimarySourceID
		}
		return nil
	})
	if err != nil {
		return nil, false, err
	}
	s.audit.Record(nil, AuditEntry{ActorID: userID, Action: "broadcast.adjusted", SubjectType: "broadcast", SubjectID: id, Changes: changes})
	if active {
		if err := s.Restart(id, userID); err != nil {
			b, _ := s.Find(id)
			return b, false, err
		}
	}
	b, err := s.Find(id)
	return b, active, err
}

func (s *BroadcastService) replaceLinks(tx orm.Query, id string, in BroadcastInput) error {
	if _, err := tx.Exec(`DELETE FROM broadcast_sources WHERE broadcast_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`DELETE FROM broadcast_destinations WHERE broadcast_id = ?`, id); err != nil {
		return err
	}
	if _, err := tx.Exec(`INSERT INTO broadcast_sources (id, broadcast_id, source_id, role, priority) VALUES (?, ?, ?, 'primary', 0)`,
		models.NewID(), id, in.PrimarySourceID); err != nil {
		return err
	}
	for i, sid := range in.FallbackSourceIDs {
		if _, err := tx.Exec(`INSERT INTO broadcast_sources (id, broadcast_id, source_id, role, priority) VALUES (?, ?, ?, 'fallback', ?)`,
			models.NewID(), id, sid, i); err != nil {
			return err
		}
	}
	for i, did := range in.DestinationIDs {
		var profile *string
		if pid := in.DestinationProfiles[did]; pid != "" {
			profile = &pid
		}
		if _, err := tx.Exec(`INSERT INTO broadcast_destinations (id, broadcast_id, destination_id, enabled, encoding_profile_id, sort) VALUES (?, ?, ?, true, ?, ?)`,
			models.NewID(), id, did, profile, i); err != nil {
			return err
		}
	}
	return nil
}

func (s *BroadcastService) Find(id string) (*models.Broadcast, error) {
	var b models.Broadcast
	err := facades.Orm().Query().With("EncodingProfile").With("Sources.Source").With("Destinations.Destination").
		Where("id", id).First(&b)
	if err != nil || b.ID == "" {
		return nil, ErrNotFound
	}
	return &b, nil
}

func (s *BroadcastService) Delete(id string, userID string) error {
	return facades.Orm().Transaction(func(tx orm.Query) error {
		var b models.Broadcast
		if err := tx.LockForUpdate().Where("id", id).First(&b); err != nil || b.ID == "" {
			return ErrNotFound
		}
		if broadcast.Status(b.Status).IsActive() && s.hasActiveRun(id) {
			return &ConflictError{Message: "Stop the broadcast before deleting it."}
		}
		s.cancelRecovery(id)
		_, err := tx.Delete(&b)
		return err
	})
}

func (s *BroadcastService) Duplicate(id, userID string) (*models.Broadcast, error) {
	b, err := s.Find(id)
	if err != nil {
		return nil, err
	}
	in := BroadcastInput{
		Name: truncate(b.Name+" (copy)", 120), Description: b.Description, EncodingProfileID: b.EncodingProfileID,
		OutputStrategy: b.OutputStrategy, RecoveryPolicy: &b.RecoveryPolicy, OverlayTemplateID: b.OverlayTemplateID, ServerID: b.ServerID,
	}
	for _, bs := range b.Sources {
		if bs.Role == "primary" {
			in.PrimarySourceID = bs.SourceID
		} else if bs.Role == "fallback" {
			in.FallbackSourceIDs = append(in.FallbackSourceIDs, bs.SourceID)
		}
	}
	in.DestinationProfiles = map[string]string{}
	for _, bd := range b.Destinations {
		in.DestinationIDs = append(in.DestinationIDs, bd.DestinationID)
		if bd.EncodingProfileID != nil {
			in.DestinationProfiles[bd.DestinationID] = *bd.EncodingProfileID
		}
	}
	return s.Create(in, userID)
}

// ---------------------------------------------------------------- lifecycle

// Start creates a run and launches FFmpeg. trigger is manual|schedule|recovery|api.
func (s *BroadcastService) Start(id, trigger, userID string) (*models.BroadcastRun, error) {
	return s.start(id, trigger, userID, 1)
}

func (s *BroadcastService) start(id, trigger, userID string, attempt int) (*models.BroadcastRun, error) {
	if trigger != "recovery" {
		s.cancelRecovery(id)
	}
	var target string
	_ = facades.Orm().Query().Raw(`SELECT COALESCE(server_id, '') FROM broadcasts WHERE id = ?`, id).Scan(&target)
	runner, rerr := RunnerFor(target)
	if rerr != nil {
		return nil, &ConflictError{Message: "The server assigned to this broadcast isn't connected. Start its agent or pick another server."}
	}
	limit := s.p.MaxRuns
	if target != "" && target != s.p.LocalServerID() {
		_ = facades.Orm().Query().Raw(`SELECT max_concurrent_runs FROM streaming_servers WHERE id = ?`, target).Scan(&limit)
	}
	limitErr := &ConflictError{Message: fmt.Sprintf("That server is already running its limit of %d broadcasts.", limit)}
	if runner.ActiveCount() >= limit {
		return nil, limitErr // cheap early answer; the transaction below is authoritative
	}

	var (
		b   *models.Broadcast
		run *models.BroadcastRun
		src *models.Source
	)
	err := facades.Orm().Transaction(func(tx orm.Query) error {
		var locked models.Broadcast
		if err := tx.LockForUpdate().Where("id", id).First(&locked); err != nil || locked.ID == "" {
			return ErrNotFound
		}
		status := broadcast.Status(locked.Status)
		allowed := status.CanStart() || (trigger == "recovery" && status == broadcast.Reconnecting)
		if !allowed {
			return &ConflictError{Message: fmt.Sprintf("The broadcast is %s and can't be started now.", status)}
		}
		full, err := s.Find(id)
		if err != nil {
			return err
		}
		b = full
		src = s.pickSource(b, attempt)
		if src == nil {
			return &ConflictError{Message: "Add a source before starting this broadcast."}
		}
		enabled := 0
		for _, d := range b.Destinations {
			if d.Enabled && d.Destination != nil && d.Destination.Enabled {
				enabled++
			}
		}
		if enabled == 0 {
			return &ConflictError{Message: "Enable at least one destination before starting."}
		}
		if err := CheckStart(b, src); err != nil {
			return err
		}

		now := carbon.NewDateTime(carbon.Now())
		serverID := s.p.LocalServerID()
		if target != "" {
			serverID = target
		}
		run = &models.BroadcastRun{
			Model: models.Model{ID: models.NewID()}, BroadcastID: id, Status: string(broadcast.Starting), Trigger: trigger,
			TriggeredBy: optional(userID), Attempt: attempt, StartedAt: now, ConfigSnapshot: s.snapshot(b, src),
			ProcessIdentity: map[string]any{},
		}
		if serverID != "" {
			run.ServerID = &serverID
			// Concurrency limit, race-free: write transactions take SQLite's
			// write lock at BEGIN (_txlock=immediate), so concurrent starts
			// run one after another and count each other's committed runs.
			// (Checking the engine alone let 5 simultaneous starts past a
			// limit of 3 in the Phase 7 load test.)
			var active int64
			if err := tx.Raw(`SELECT count(*) FROM broadcast_runs WHERE server_id = ? AND status IN ('starting','live','reconnecting','stopping')`, serverID).Scan(&active); err != nil {
				return err
			}
			if active >= int64(limit) {
				return limitErr
			}
		}
		if err := tx.Create(run); err != nil {
			if sqlitedb.IsUnique(err, "broadcast_runs.broadcast_id") {
				return &ConflictError{Message: "This broadcast is already running."}
			}
			return err
		}
		for _, bd := range b.Destinations {
			if bd.Enabled && bd.Destination != nil && bd.Destination.Enabled {
				if _, err := tx.Exec(`INSERT INTO broadcast_run_outputs (id, run_id, destination_id, status) VALUES (?, ?, ?, 'connecting')`,
					models.NewID(), run.ID, bd.DestinationID); err != nil {
					return err
				}
			}
		}
		if _, err := tx.Model(&models.Broadcast{}).Where("id", id).Update("status", string(broadcast.Starting)); err != nil {
			return err
		}
		return s.event(tx, id, &run.ID, "starting", string(status), string(broadcast.Starting),
			map[string]any{"trigger": trigger, "attempt": attempt, "source": src.Name})
	})
	if err != nil {
		return nil, err
	}
	s.publishStatus(id, string(broadcast.Starting), run)

	// One connection per IPTV account: this run takes it (previews on the
	// same account stop). Another broadcast of the same stream on the same
	// server shares it through the engine's source relay; any other
	// broadcast on the account blocks the start.
	if full, ferr := s.sources.FullURL(src); ferr == nil {
		share := ""
		if ShareSources() && ffmpeg.InputType(src.Type).Shareable() {
			node := target
			if node == "" {
				node = s.p.LocalServerID()
			}
			share = strings.Join([]string{node, full, src.Options.UserAgent, src.Options.Referer}, "\x00")
		}
		_, err = IPTVGuard().AcquireShared(full, ConnBroadcast, run.ID, b.Name, share, nil)
	}
	var spec broadcast.RunSpec
	if err == nil {
		spec, err = s.buildSpec(b, src, run.ID)
	}
	if err == nil {
		var identity process.Identity
		identity, err = runner.Start(spec)
		if err == nil {
			_, _ = facades.Orm().Query().Exec(`UPDATE broadcast_runs SET process_identity = ?, updated_at = now() WHERE id = ?`,
				fmt.Sprintf(`{"pid":%d,"start_ticks":%d,"boot_id":%q,"run_id":%q}`, identity.PID, identity.StartTicks, identity.BootID, identity.RunID), run.ID)
			if userID != "" {
				s.audit.Record(nil, AuditEntry{ActorID: userID, Action: "broadcast.started", SubjectType: "broadcast", SubjectID: id,
					Changes: map[string]any{"run_id": run.ID, "trigger": trigger}})
			}
			return run, nil
		}
	}
	// Could not even launch: the run fails immediately and recovery decides what's next.
	msg := userMessage(err)
	s.finishRun(run.ID, id, broadcast.Failed, "error", msg, false, 0, attempt)
	return nil, &ConflictError{Message: msg}
}

// pickSource returns the primary source, switching to fallbacks after two
// failed attempts on each (when the policy allows it).
func (s *BroadcastService) pickSource(b *models.Broadcast, attempt int) *models.Source {
	var primary *models.Source
	var fallbacks []*models.Source
	for _, bs := range b.Sources {
		if bs.Source == nil {
			continue
		}
		switch bs.Role {
		case "primary":
			primary = bs.Source
		case "fallback":
			fallbacks = append(fallbacks, bs.Source)
		}
	}
	all := append([]*models.Source{}, fallbacks...)
	if primary != nil {
		all = append([]*models.Source{primary}, fallbacks...)
	}
	if len(all) == 0 {
		return nil
	}
	if !b.RecoveryPolicy.UseFallbackSource || len(all) == 1 {
		return all[0]
	}
	return all[((attempt-1)/2)%len(all)]
}

// effectiveProfileID: per-broadcast override, then the destination's own
// profile, then the broadcast's.
func effectiveProfileID(b *models.Broadcast, bd *models.BroadcastDestination) string {
	if bd.EncodingProfileID != nil && *bd.EncodingProfileID != "" {
		return *bd.EncodingProfileID
	}
	if bd.Destination != nil && bd.Destination.EncodingProfileID != nil && *bd.Destination.EncodingProfileID != "" {
		return *bd.Destination.EncodingProfileID
	}
	return b.EncodingProfileID
}

// buildSpec plans the run: destinations are grouped by output profile, each
// group is encoded once, and a group with several destinations is fanned out
// (or uses tee when the broadcast asks for it).
func (s *BroadcastService) buildSpec(b *models.Broadcast, src *models.Source, runID string) (broadcast.RunSpec, error) {
	input, err := s.sources.Input(src)
	if err != nil {
		return broadcast.RunSpec{}, err
	}
	secrets := []string{input.URL}
	if input.Type == ffmpeg.InputRTMP || input.Type == ffmpeg.InputSRT {
		if _, err := s.p.Policy.CheckURL(context.Background(), input.URL, "rtmp", "rtmps", "srt"); err != nil {
			return broadcast.RunSpec{}, fmt.Errorf("source address not allowed: %w", err)
		}
	}

	type target struct {
		id, label, url string
		format         ffmpeg.OutputFormat
	}
	groups := map[string][]target{}
	var order []string
	// RTMP(S)/SRT endpoints this run talks to, checked against the egress
	// policy here; they bypass the HTTP egress proxy (see noProxyFor).
	direct := []string{}
	if input.Type == ffmpeg.InputRTMP || input.Type == ffmpeg.InputSRT {
		direct = append(direct, input.URL)
	}
	for _, bd := range b.Destinations {
		if !bd.Enabled || bd.Destination == nil || !bd.Destination.Enabled {
			continue
		}
		u, key, err := s.dests.OutputURL(bd.Destination)
		if err != nil {
			return broadcast.RunSpec{}, fmt.Errorf("destination %q: %w", bd.Destination.Name, err)
		}
		if _, err := s.p.Policy.CheckURL(context.Background(), u, "rtmp", "rtmps", "srt"); err != nil {
			return broadcast.RunSpec{}, fmt.Errorf("destination %q address not allowed: %w", bd.Destination.Name, err)
		}
		if key != "" {
			secrets = append(secrets, key)
		}
		secrets = append(secrets, u)
		direct = append(direct, u)
		format := ffmpeg.FormatFLV
		if strings.HasPrefix(u, "srt://") {
			format = ffmpeg.FormatMPEGTS
		}
		pid := effectiveProfileID(b, bd)
		if _, ok := groups[pid]; !ok {
			order = append(order, pid)
		}
		groups[pid] = append(groups[pid], target{id: bd.DestinationID, label: bd.Destination.Name, url: u, format: format})
	}

	var profiles []models.EncodingProfile
	if err := facades.Orm().Query().Where("id IN ?", order).Find(&profiles); err != nil {
		return broadcast.RunSpec{}, err
	}
	byID := map[string]*models.EncodingProfile{}
	for i := range profiles {
		byID[profiles[i].ID] = &profiles[i]
	}

	// HLS master playlists: hand FFmpeg the single variant that suits the
	// tallest output, instead of letting it pull several variants at once.
	maxHeight := 0
	for _, p := range profiles {
		if p.Video.Encoder == "copy" || p.Video.Height == 0 {
			maxHeight = 0
			break
		}
		maxHeight = max(maxHeight, p.Video.Height)
	}
	if input.Type == ffmpeg.InputHLS {
		before := input.URL
		s.sources.PinHLSVariant(context.Background(), &input, maxHeight)
		if input.URL != before {
			secrets = append(secrets, input.URL)
		}
	}

	spec := broadcast.RunSpec{RunID: runID, BroadcastID: b.ID, Secrets: secrets, ShareInput: ShareSources()}

	var compiled *overlay.Compiled
	if b.OverlayTemplateID != nil {
		fps := 30
		if p := byID[order[0]]; p != nil && p.Video.FPS > 0 {
			fps = p.Video.FPS
		}
		dir := s.overlayRunDir(runID)
		srv := ""
		if b.ServerID != nil {
			srv = *b.ServerID
		}
		local := srv == "" || srv == s.p.LocalServerID()
		// Swappable layers (saves go on air without a restart) locally and
		// on agents that can receive the new images.
		swappable := local || RemoteHas(srv, node.FeatureOverlayFile)
		target := CompileTarget{Dir: dir, FPS: fps, Height: maxHeight, Static: swappable, Start: time.Now()}
		var err error
		if compiled, err = Overlays().CompileFor(context.Background(), *b.OverlayTemplateID, target); err != nil {
			return broadcast.RunSpec{}, err
		}
		s.rememberOverlay(runID, b.ID, srv, dir, *b.OverlayTemplateID, compiled, target)
	}
	// GPU: encode (and decode) on the server's graphics card when allowed.
	var hw hwPlan
	if gpuAllowed(b.ID) {
		srv := ""
		if b.ServerID != nil {
			srv = *b.ServerID
		}
		hw = planHardware(capsFor(srv, s.p.Capabilities()))
	}
	rememberGPURun(runID, hw.used())
	for _, pid := range order {
		prof, ok := byID[pid]
		if !ok {
			return broadcast.RunSpec{}, fmt.Errorf("encoding profile %s no longer exists", pid)
		}
		targets := groups[pid]
		in := input
		if hw.decoder != "" && in.Type != ffmpeg.InputConcat {
			in.HWAccel, in.HWDevice = hw.decoder, hw.device
		}
		g := broadcast.GroupSpec{Key: prof.Name, Pipeline: ffmpeg.PipelineSpec{Input: in, Profile: ffmpeg.Accelerate(prof.Spec(), hw.encoder),
			GPUIndex: hw.gpu, VAAPIDevice: hw.device}}
		if hw.encoder != "" && g.Pipeline.Profile.Video.Encoder != prof.Video.Encoder {
			g.Key = prof.Name + " (GPU " + hw.encoder + ")"
		}
		if compiled != nil {
			g.Pipeline.FilterComplex, g.Pipeline.ExtraInputs = compiled.Graph, compiled.Inputs
		}
		fan := b.OutputStrategy == "fanout" || (b.OutputStrategy == "auto" && len(targets) > 1)
		switch {
		case fan:
			for _, t := range targets {
				g.Pushers = append(g.Pushers, broadcast.PusherSpec{DestinationID: t.id, Label: t.label, URL: t.url, Format: t.format})
			}
		default:
			for _, t := range targets {
				g.Pipeline.Outputs = append(g.Pipeline.Outputs, ffmpeg.OutputSpec{ID: t.id, URL: t.url, Format: t.format})
			}
			g.Pipeline.Strategy = ffmpeg.StrategySingle
			if len(targets) > 1 {
				g.Pipeline.Strategy = ffmpeg.StrategyTee
			}
		}
		if len(spec.Groups) == 0 && b.ServerID != nil && *b.ServerID != "" && *b.ServerID != s.p.LocalServerID() {
			// The Studio previews this source through the agent, which
			// holds its connection.
			s.mu.Lock()
			s.remoteSources[src.ID] = remoteSource{serverID: *b.ServerID, runID: runID}
			s.mu.Unlock()
		}
		if len(spec.Groups) == 0 && (b.ServerID == nil || *b.ServerID == "" || *b.ServerID == s.p.LocalServerID()) {
			// One frame a second of the source, for the Studio while this
			// run holds the source's only connection.
			if p := s.snapshotPath(runID); p != "" {
				g.Pipeline.Snapshot = p
				s.mu.Lock()
				s.snapshots[src.ID] = runSnapshot{runID: runID, path: p}
				s.mu.Unlock()
			}
		}
		spec.Groups = append(spec.Groups, g)
	}
	if len(spec.Groups) == 0 {
		return broadcast.RunSpec{}, &ConflictError{Message: "Enable at least one destination before starting."}
	}
	env, err := s.p.FFmpegEnv()
	if err != nil {
		return broadcast.RunSpec{}, err
	}
	if hosts := noProxyFor(direct); hosts != "" {
		env = withEnv(env, "no_proxy", hosts)
	}
	if compiled != nil {
		if compiled.TZ != "" {
			env = withEnv(env, "TZ", compiled.TZ)
		}
		spec.Files = compiled.Files
	}
	spec.Env = env
	return spec, nil
}

// ShareSources reports whether broadcasts of the same network source on one
// server share a single connection (STREAMLY_SHARE_SOURCES, default on).
func ShareSources() bool {
	return cast.ToBool(facades.Config().Env("STREAMLY_SHARE_SOURCES", true))
}

func (s *BroadcastService) overlayLabels(templateID string, live map[string]string) map[string]string {
	labels := map[string]string{}
	if t, err := Overlays().Find(templateID); err == nil {
		names := map[string]string{}
		for _, e := range t.Elements {
			names[e.ID] = e.Name
			if names[e.ID] == "" {
				names[e.ID] = strings.ReplaceAll(e.Type, "_", " ")
			}
		}
		for key := range live {
			id, part, _ := strings.Cut(key, ":")
			labels[key] = names[id]
			if part != "" {
				labels[key] += " (" + part + ")"
			}
		}
	}
	return labels
}

func (s *BroadcastService) rememberOverlay(runID, broadcastID, serverID, dir, templateID string, c *overlay.Compiled, t CompileTarget) {
	o := &runOverlay{runID: runID, broadcastID: broadcastID, serverID: serverID, dir: dir, live: c.LiveText,
		labels: s.overlayLabels(templateID, c.LiveText), templateID: templateID, height: t.Height, fps: t.FPS, start: t.Start}
	if t.Static {
		o.static, o.signature = c.Static, c.Signature
	}
	o.save()
	s.mu.Lock()
	s.overlays[runID] = o
	s.mu.Unlock()
}

// restoreOverlay reloads the live-text manifest of an active run.
func (s *BroadcastService) restoreOverlay(broadcastID string) *runOverlay {
	var run models.BroadcastRun
	if err := facades.Orm().Query().Where("broadcast_id", broadcastID).Where("status IN ?", []string{"starting", "live", "reconnecting"}).First(&run); err != nil || run.ID == "" {
		return nil
	}
	dir := s.overlayRunDir(run.ID)
	b, err := os.ReadFile(filepath.Join(dir, "live.json"))
	if err != nil {
		return nil
	}
	var m overlayManifest
	if json.Unmarshal(b, &m) != nil {
		return nil
	}
	o := &runOverlay{runID: run.ID, broadcastID: broadcastID, serverID: m.ServerID, dir: dir, live: m.Live, labels: m.Labels,
		templateID: m.TemplateID, static: m.Static, signature: m.Signature, height: m.Height, fps: m.FPS, start: m.Start, rev: m.Rev}
	s.mu.Lock()
	s.overlays[run.ID] = o
	s.mu.Unlock()
	return o
}

// LiveApply reports what happened to one running broadcast when its overlay
// was saved.
type LiveApply struct {
	BroadcastID string `json:"broadcast_id"`
	Name        string `json:"name"`
	Applied     bool   `json:"applied"`
	Reason      string `json:"reason,omitempty"` // why a restart is needed
}

// ApplyOverlay puts a saved overlay on air in every running broadcast that
// uses it, without restarting FFmpeg, when only fixed layers and texts
// changed: their PNGs and text files are replaced and FFmpeg picks them up
// within about two seconds. Other changes need a restart, reported back.
func (s *BroadcastService) ApplyOverlay(ctx context.Context, templateID string) []LiveApply {
	var ids []string
	_ = facades.Orm().Query().Raw(`SELECT id FROM broadcasts WHERE overlay_template_id = ? AND status IN ('starting', 'live', 'reconnecting')`, templateID).Pluck("id", &ids)
	out := []LiveApply{}
	for _, id := range ids {
		res := LiveApply{BroadcastID: id, Name: s.name(id)}
		o := s.activeOverlay(id)
		switch {
		case o == nil || o.templateID != templateID:
			res.Reason = "It started with another version of the overlay."
		case o.signature == "" && o.serverID != "" && o.serverID != s.p.LocalServerID():
			res.Reason = "This server's agent is older and applies overlay changes when the broadcast restarts. Update it (Servers), then restart once."
		case o.signature == "":
			res.Reason = "This broadcast was started by an older version of Streamly. Restart it once; after that, saves go on air without a restart."
		default:
			if err := s.applyTo(ctx, o); err != nil {
				res.Reason = err.Error()
			} else {
				res.Applied = true
			}
		}
		out = append(out, res)
	}
	return out
}

var errNeedsRestart = errors.New("Clocks, dates, countdowns, tickers or layers with a timeline (appear, disappear, fade) changed; those need a restart. Logos, images, shapes and text never do.")

func (s *BroadcastService) applyTo(ctx context.Context, o *runOverlay) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	rev := o.rev + 1
	dir := filepath.Join(o.dir, fmt.Sprintf("rev%d", rev))
	keep := make([]int, len(o.static))
	for i, sl := range o.static {
		keep[i] = sl.Segment
	}
	// Render into the new directory first; swap only if the structure holds.
	staging := filepath.Join(dir, "static")
	if err := os.MkdirAll(staging, 0o750); err != nil {
		return err
	}
	c, err := Overlays().CompileFor(ctx, o.templateID, CompileTarget{Dir: dir, StaticDir: staging, FPS: o.fps, Height: o.height, Static: true, Start: o.start, Keep: keep})
	if err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	if err := sameStructure(o, c); err != nil {
		_ = os.RemoveAll(dir)
		return err
	}
	// On an agent, the new images and texts are sent to it as well.
	var remote *RemoteNode
	if o.serverID != "" && o.serverID != s.p.LocalServerID() {
		if remote = Nodes().get(o.serverID); remote == nil {
			_ = os.RemoveAll(dir)
			return errors.New("the server running this broadcast isn't connected")
		}
	}
	// Texts of live layers (tickers): write them where FFmpeg reads them.
	inStatic := map[string]bool{}
	for _, sl := range c.Static {
		for _, k := range sl.Texts {
			inStatic[k] = true
		}
	}
	live := map[string]string{}
	for key, path := range c.LiveText {
		if inStatic[key] {
			live[key] = path // re-rendered from the new directory from now on
			continue
		}
		old, ok := o.live[key]
		if !ok {
			_ = os.RemoveAll(dir)
			return errNeedsRestart
		}
		text, _ := os.ReadFile(path)
		if err := atomicWrite(old, string(text)); err != nil {
			return err
		}
		if remote != nil {
			if err := remote.SetText(o.runID, old, string(text)); err != nil {
				return fmt.Errorf("couldn't update the text on the server: %w", err)
			}
		}
		live[key] = old
	}
	// Swap the PNGs.
	for i, sl := range c.Static {
		if err := os.Rename(sl.Path, o.static[i].Path); err != nil {
			return err
		}
		c.Static[i].Path = o.static[i].Path
		if remote != nil {
			if err := s.pushLayer(remote, o.runID, o.static[i].Path); err != nil {
				return err
			}
		}
	}
	if o.rev > 0 {
		_ = os.RemoveAll(filepath.Join(o.dir, fmt.Sprintf("rev%d", o.rev)))
	}
	o.rev, o.static, o.live = rev, c.Static, live
	o.labels = s.overlayLabels(o.templateID, live)
	o.save()
	s.p.Logger.Info("overlay applied on air", "broadcast_id", o.broadcastID, "run_id", o.runID, "rev", rev)
	return nil
}

// pushLayer sends a rendered layer PNG to the agent running the broadcast.
func (s *BroadcastService) pushLayer(n *RemoteNode, runID, path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := n.SetFile(runID, path, data); err != nil {
		return fmt.Errorf("couldn't send the overlay to the server: %w", err)
	}
	return nil
}

// sameStructure: the new compile only differs in PNG content and texts.
func sameStructure(o *runOverlay, c *overlay.Compiled) error {
	if len(c.Static) != len(o.static) || c.Signature != o.signature {
		return errNeedsRestart
	}
	for i := range c.Static {
		if c.Static[i].Segment != o.static[i].Segment {
			return errNeedsRestart
		}
	}
	return nil
}

func (s *BroadcastService) forgetOverlay(runID string) {
	s.mu.Lock()
	o := s.overlays[runID]
	delete(s.overlays, runID)
	s.mu.Unlock()
	if o != nil {
		_ = os.RemoveAll(o.dir)
	}
	// Also by path: after a restart the map is empty, but the run's
	// directory from before is still on disk.
	_ = os.RemoveAll(s.overlayRunDir(runID))
}

func (s *BroadcastService) overlayRunDir(runID string) string {
	return filepath.Join(s.p.MediaRoot, "..", "overlay-runs", runID)
}

// sweepOverlayDirs removes render directories of runs that are no longer
// active (left behind by crashes before this cleanup existed).
func (s *BroadcastService) sweepOverlayDirs() {
	root := filepath.Join(s.p.MediaRoot, "..", "overlay-runs")
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	var active []string
	_ = facades.Orm().Query().Raw(`SELECT id FROM broadcast_runs WHERE ended_at IS NULL`).Scan(&active)
	keep := make(map[string]bool, len(active))
	for _, id := range active {
		keep[id] = true
	}
	for _, e := range entries {
		if e.IsDir() && !keep[e.Name()] {
			_ = os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
}

// LiveTextEntry is an overlay text that can be changed while on air.
type LiveTextEntry struct {
	Key   string `json:"key"`
	Label string `json:"label"`
	Text  string `json:"text"`
}

func (s *BroadcastService) activeOverlay(broadcastID string) *runOverlay {
	s.mu.Lock()
	var found *runOverlay
	for runID, o := range s.overlays {
		if o.broadcastID != broadcastID {
			continue
		}
		if r, err := RunnerFor(o.serverID); err == nil && r.IsTracked(runID) {
			found = o
		}
	}
	s.mu.Unlock()
	if found != nil {
		return found
	}
	if o := s.restoreOverlay(broadcastID); o != nil {
		if r, err := RunnerFor(o.serverID); err == nil && r.IsTracked(o.runID) {
			return o
		}
	}
	return nil
}

// LiveTexts lists the editable overlay texts of the running broadcast.
func (s *BroadcastService) LiveTexts(broadcastID string) []LiveTextEntry {
	o := s.activeOverlay(broadcastID)
	out := []LiveTextEntry{}
	if o == nil {
		return out
	}
	for key, path := range o.live {
		text, _ := os.ReadFile(path)
		out = append(out, LiveTextEntry{Key: key, Label: o.labels[key], Text: string(text)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Label < out[j].Label })
	return out
}

// SetLiveText replaces an overlay text on air. FFmpeg re-reads the file
// every frame; the rename makes the change atomic (no half-written text).
func (s *BroadcastService) SetLiveText(broadcastID, key, text, userID string) error {
	o := s.activeOverlay(broadcastID)
	if o == nil {
		return &ConflictError{Message: "The broadcast isn't live with an overlay."}
	}
	path, ok := o.live[key]
	if !ok {
		return ErrNotFound
	}
	if len(text) > 2000 || strings.ContainsRune(text, 0) {
		return fieldError("text", "Text must be under 2000 characters.")
	}
	// Keep the control-plane copy current (it is what LiveTexts reads) and
	// update the file FFmpeg actually reads, locally or on the agent.
	if err := atomicWrite(path, text); err != nil {
		return err
	}
	// Texts inside a fixed layer are part of its PNG: render it again.
	remote := o.serverID != "" && o.serverID != s.p.LocalServerID()
	var rerendered []string
	o.mu.Lock()
	for _, sl := range o.static {
		if slices.Contains(sl.Texts, key) {
			if err := Overlays().RenderStatic(context.Background(), sl, sl.Path); err != nil {
				o.mu.Unlock()
				return err
			}
			rerendered = append(rerendered, sl.Path)
		}
	}
	o.mu.Unlock()
	if remote && len(rerendered) > 0 {
		n := Nodes().get(o.serverID)
		if n == nil {
			return &ConflictError{Message: "The server running this broadcast isn't connected."}
		}
		for _, p := range rerendered {
			if err := s.pushLayer(n, o.runID, p); err != nil {
				return &ConflictError{Message: err.Error()}
			}
		}
	}
	if o.serverID != "" && o.serverID != s.p.LocalServerID() {
		r, err := RunnerFor(o.serverID)
		if err != nil {
			return &ConflictError{Message: "The server running this broadcast isn't connected."}
		}
		if err := r.SetText(o.runID, path, text); err != nil {
			return &ConflictError{Message: "Couldn't update the text on the server: " + err.Error()}
		}
	}
	if userID != "" {
		s.audit.Record(nil, AuditEntry{ActorID: userID, Action: "broadcast.overlay_text_changed", SubjectType: "broadcast",
			SubjectID: broadcastID, Changes: map[string]any{"key": key}})
	}
	return nil
}

// RunOutput records a destination's state within a run and updates the
// destination's health.
func (s *BroadcastService) RunOutput(runID, broadcastID string, u broadcast.OutputUpdate) {
	now := carbon.NewDateTime(carbon.Now())
	update := map[string]any{"status": string(u.Status), "reconnect_count": u.Reconnects}
	if u.BytesSent > 0 {
		update["bytes_sent"] = u.BytesSent
	}
	if u.Error != "" {
		update["last_error"], update["last_error_at"] = truncate(u.Error, 1000), now
	}
	q := facades.Orm().Query()
	if _, err := q.Model(&models.BroadcastRunOutput{}).Where("run_id", runID).Where("destination_id", u.DestinationID).Update(update); err != nil {
		s.p.Logger.Warn("update run output", "run_id", runID, "error", err)
	}
	if u.Status == broadcast.OutputLive {
		_, _ = q.Exec(`UPDATE broadcast_run_outputs SET connected_at = COALESCE(connected_at, now()) WHERE run_id = ? AND destination_id = ?`, runID, u.DestinationID)
	}
	health := map[broadcast.OutputStatus]string{broadcast.OutputLive: "healthy", broadcast.OutputReconnecting: "degraded"}[u.Status]
	if health != "" {
		dest := map[string]any{"health_status": health}
		if u.Error != "" {
			dest["last_error"], dest["last_error_at"] = truncate(u.Error, 1000), now
		}
		_, _ = q.Model(&models.Destination{}).Where("id", u.DestinationID).Update(dest)
	}
	s.p.Hub.Publish("broadcast:"+broadcastID, "run.output", map[string]any{"run_id": runID, "output": u}, false)
	if u.Status == broadcast.OutputReconnecting && u.Reconnects == 3 {
		var dest string
		_ = facades.Orm().Query().Raw(`SELECT name FROM destinations WHERE id = ?`, u.DestinationID).Scan(&dest)
		Notify().Emit(NotificationEvent{Type: "destination.failed", Title: dest + " keeps disconnecting",
			Body: fmt.Sprintf("%s failed 3 times on %s: %s", dest, s.name(broadcastID), u.Error), Link: "/broadcasts/" + broadcastID,
			DedupeKey: runID + u.DestinationID, Data: map[string]any{"broadcast_id": broadcastID, "destination_id": u.DestinationID, "error": u.Error}})
	}
}

// closeOutputs finalizes every destination of a run when it ends.
func (s *BroadcastService) closeOutputs(runID string, failed bool, errMsg string) {
	status := "stopped"
	if failed {
		status = "failed"
	}
	if failed && errMsg != "" {
		_, _ = facades.Orm().Query().Exec(`UPDATE broadcast_run_outputs SET status = ?, last_error = COALESCE(last_error, ?), last_error_at = COALESCE(last_error_at, now())
			WHERE run_id = ? AND status <> 'stopped'`, status, truncate(errMsg, 1000), runID)
	} else {
		_, _ = facades.Orm().Query().Exec(`UPDATE broadcast_run_outputs SET status = ? WHERE run_id = ? AND status NOT IN ('stopped', 'failed')`, status, runID)
	}
}

// Stop ends the active run (or cancels a pending recovery).
func (s *BroadcastService) Stop(id, userID string) error {
	if s.cancelRecovery(id) {
		err := facades.Orm().Transaction(func(tx orm.Query) error {
			var b models.Broadcast
			if err := tx.LockForUpdate().Where("id", id).First(&b); err != nil || b.ID == "" {
				return ErrNotFound
			}
			if _, err := tx.Model(&models.Broadcast{}).Where("id", id).Update("status", string(broadcast.Stopped)); err != nil {
				return err
			}
			return s.event(tx, id, nil, "stopped", b.Status, string(broadcast.Stopped), map[string]any{"reason": "recovery cancelled"})
		})
		if err == nil {
			s.publishStatus(id, string(broadcast.Stopped), nil)
		}
		return err
	}

	var run models.BroadcastRun
	var from string
	settled := false
	err := facades.Orm().Transaction(func(tx orm.Query) error {
		var b models.Broadcast
		if err := tx.LockForUpdate().Where("id", id).First(&b); err != nil || b.ID == "" {
			return ErrNotFound
		}
		from = b.Status
		if err := tx.Where("broadcast_id", id).Where("status IN ?", []string{"starting", "live", "reconnecting", "stopping"}).
			First(&run); err != nil || run.ID == "" {
			if !broadcast.Status(b.Status).IsActive() {
				return &ConflictError{Message: "This broadcast isn't running."}
			}
			// It shows as running but nothing runs it (its server went
			// away mid-recovery, for example): just mark it stopped.
			settled = true
			if _, err := tx.Model(&models.Broadcast{}).Where("id", id).Update("status", string(broadcast.Stopped)); err != nil {
				return err
			}
			return s.event(tx, id, nil, "stopped", from, string(broadcast.Stopped), map[string]any{"reason": "no running process"})
		}
		if run.Status == string(broadcast.Stopping) {
			return nil
		}
		if _, err := tx.Model(&models.BroadcastRun{}).Where("id", run.ID).Update("status", string(broadcast.Stopping)); err != nil {
			return err
		}
		if _, err := tx.Model(&models.Broadcast{}).Where("id", id).Update("status", string(broadcast.Stopping)); err != nil {
			return err
		}
		return s.event(tx, id, &run.ID, "stopping", from, string(broadcast.Stopping), nil)
	})
	if err != nil {
		return err
	}
	if settled {
		s.publishStatus(id, string(broadcast.Stopped), nil)
		if userID != "" {
			s.audit.Record(nil, AuditEntry{ActorID: userID, Action: "broadcast.stopped", SubjectType: "broadcast", SubjectID: id,
				Changes: map[string]any{"reason": "no running process"}})
		}
		return nil
	}
	s.publishStatus(id, string(broadcast.Stopping), &run)
	if userID != "" {
		s.audit.Record(nil, AuditEntry{ActorID: userID, Action: "broadcast.stopped", SubjectType: "broadcast", SubjectID: id,
			Changes: map[string]any{"run_id": run.ID}})
	}
	runner, rerr := RunnerFor(deref(run.ServerID))
	if rerr != nil {
		// The server is gone; close the run. If the agent comes back with
		// this run still going, it is told to stop it then.
		s.finishRun(run.ID, id, broadcast.Stopped, "user_stop", "", false, 0, run.Attempt)
		s.restartIfAsked(id)
		return nil
	}
	if err := runner.Stop(run.ID); errors.Is(err, broadcast.ErrRunNotFound) {
		// No process on this node (e.g. lost in a restart): close the run
		// directly. No exit report will come, so a Restart starts it here.
		s.finishRun(run.ID, id, broadcast.Stopped, "user_stop", "", false, 0, run.Attempt)
		s.restartIfAsked(id)
	}
	return nil
}

// restartIfAsked starts a broadcast again when Restart asked for it and the
// stop completed without an exit report.
func (s *BroadcastService) restartIfAsked(id string) {
	s.mu.Lock()
	restart := s.restarting[id]
	delete(s.restarting, id)
	s.mu.Unlock()
	if restart {
		if _, err := s.Start(id, "manual", ""); err != nil {
			s.p.Logger.Warn("restart failed", "broadcast_id", id, "error", err)
		}
	}
}

// Restart stops the broadcast and starts it again once FFmpeg has exited.
func (s *BroadcastService) Restart(id, userID string) error {
	s.mu.Lock()
	s.restarting[id] = true
	s.mu.Unlock()
	if err := s.Stop(id, userID); err != nil {
		s.mu.Lock()
		delete(s.restarting, id)
		s.mu.Unlock()
		var ce *ConflictError
		if errors.As(err, &ce) {
			_, serr := s.Start(id, "manual", userID)
			return serr
		}
		return err
	}
	return nil
}

// ---------------------------------------------------------------- engine hooks

func (s *BroadcastService) RunLive(runID, broadcastID string) {
	var attempt int
	err := facades.Orm().Transaction(func(tx orm.Query) error {
		var b models.Broadcast
		if err := tx.LockForUpdate().Where("id", broadcastID).First(&b); err != nil || b.ID == "" {
			return ErrNotFound
		}
		var run models.BroadcastRun
		if err := tx.Where("id", runID).First(&run); err != nil || run.ID == "" {
			return ErrNotFound
		}
		if run.Status != string(broadcast.Starting) && run.Status != string(broadcast.Reconnecting) {
			return nil
		}
		attempt = run.Attempt
		now := carbon.NewDateTime(carbon.Now())
		if _, err := tx.Model(&models.BroadcastRun{}).Where("id", runID).Update(map[string]any{"status": "live", "live_at": now}); err != nil {
			return err
		}
		if _, err := tx.Model(&models.Broadcast{}).Where("id", broadcastID).Update("status", "live"); err != nil {
			return err
		}
		typ := "live"
		if attempt > 1 {
			typ = "recovered"
		}
		return s.event(tx, broadcastID, &runID, typ, b.Status, "live", map[string]any{"attempt": attempt})
	})
	if err != nil {
		s.p.Logger.Error("mark run live", "run_id", runID, "error", err)
		return
	}
	s.publishStatus(broadcastID, "live", &models.BroadcastRun{Model: models.Model{ID: runID}, Status: "live", Attempt: attempt})
	if attempt == 1 {
		Notify().Emit(NotificationEvent{Type: "broadcast.live", Title: s.name(broadcastID) + " is live",
			Body: "The broadcast is on air.", Link: "/broadcasts/" + broadcastID, DedupeKey: runID,
			Data: map[string]any{"broadcast_id": broadcastID, "run_id": runID}})
	}
	if attempt > 1 {
		Notify().Emit(NotificationEvent{Type: "broadcast.recovered", Title: s.name(broadcastID) + " is live again",
			Body: fmt.Sprintf("Recovered on attempt %d.", attempt), Link: "/broadcasts/" + broadcastID, DedupeKey: broadcastID,
			Data: map[string]any{"broadcast_id": broadcastID, "attempt": attempt}})
	}
}

func (s *BroadcastService) name(broadcastID string) string {
	var n string
	_ = facades.Orm().Query().Raw(`SELECT name FROM broadcasts WHERE id = ?`, broadcastID).Scan(&n)
	if n == "" {
		return "A broadcast"
	}
	return n
}

func (s *BroadcastService) RunProgress(runID, broadcastID string, p ffmpeg.Progress) {
	s.p.Hub.Publish("broadcast:"+broadcastID, "run.progress", map[string]any{"run_id": runID, "progress": p}, true)
	PublishOwned("overview", BroadcastOwner(broadcastID), "run.progress", map[string]any{"run_id": runID, "broadcast_id": broadcastID,
		"bitrate_kbps": p.BitrateKbps, "fps": p.FPS, "speed": p.Speed}, true)

	bucket := p.At.Truncate(10 * time.Second)
	s.mu.Lock()
	cur, ok := s.stats[runID]
	var flush *statBucket
	if !ok {
		s.stats[runID] = &statBucket{bucket: bucket, last: p}
	} else if bucket.After(cur.bucket) {
		flush = &statBucket{bucket: cur.bucket, last: cur.last}
		cur.bucket, cur.last = bucket, p
	} else {
		cur.last = p
	}
	s.mu.Unlock()
	if flush != nil {
		s.writeStat(runID, flush)
	}
}

func (s *BroadcastService) writeStat(runID string, b *statBucket) {
	_, err := facades.Orm().Query().Exec(`INSERT INTO broadcast_statistics (run_id, bucket, fps, bitrate_kbps, speed, frames, dropped_frames, dup_frames)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?) ON CONFLICT (run_id, bucket) DO NOTHING`,
		runID, b.bucket, b.last.FPS, b.last.BitrateKbps, b.last.Speed, b.last.Frame, b.last.DropFrames, b.last.DupFrames)
	if err != nil {
		s.p.Logger.Warn("write statistics", "run_id", runID, "error", err)
	}
}

func (s *BroadcastService) RunLogs(runID, broadcastID string, lines []ffmpeg.LogLine) {
	s.p.Hub.Publish("broadcast:"+broadcastID+":logs", "run.logs", map[string]any{"run_id": runID, "lines": lines}, true)

	// Persist warnings and errors, at most 20 per second per run.
	now := time.Now().UTC()
	s.mu.Lock()
	budget, ok := s.logBudget[runID]
	if !ok {
		budget = &logBudget{}
		s.logBudget[runID] = budget
	}
	s.mu.Unlock()
	for _, l := range lines {
		if l.Level != ffmpeg.LevelError && l.Level != ffmpeg.LevelWarning {
			continue
		}
		s.mu.Lock()
		if now.Truncate(time.Second) != budget.second {
			budget.second, budget.count = now.Truncate(time.Second), 0
		}
		budget.count++
		over := budget.count > 20
		s.mu.Unlock()
		if over {
			continue
		}
		_, _ = facades.Orm().Query().Exec(`INSERT INTO broadcast_logs (run_id, level, category, message, occurred_at) VALUES (?, ?, ?, ?, ?)`,
			runID, string(l.Level), string(l.Category), truncate(l.Message, 2000), now)
	}
}

func (s *BroadcastService) RunExited(r broadcast.ExitReport) {
	if s.shuttingDown.Load() {
		// Streamly is shutting down: leave the run active so the next boot's
		// reconciliation recovers it instead of recording a user stop.
		return
	}
	s.mu.Lock()
	if cur, ok := s.stats[r.RunID]; ok {
		defer s.writeStat(r.RunID, &statBucket{bucket: cur.bucket, last: cur.last})
		delete(s.stats, r.RunID)
	}
	delete(s.logBudget, r.RunID)
	restart := s.restarting[r.BroadcastID]
	delete(s.restarting, r.BroadcastID)
	stopReason := s.stopReasons[r.BroadcastID]
	delete(s.stopReasons, r.BroadcastID)
	if stopReason == "" {
		stopReason = "user_stop"
	}
	s.mu.Unlock()

	var run models.BroadcastRun
	_ = facades.Orm().Query().Where("id", r.RunID).First(&run)

	switch {
	case r.Requested:
		s.finishRun(r.RunID, r.BroadcastID, broadcast.Stopped, stopReason, "", r.WentLive, r.Uptime, run.Attempt)
		if !restart {
			why := map[string]string{"schedule_end": "Its schedule ended.", "user_stop": "Someone stopped it.", "shutdown": "The server is shutting down."}[stopReason]
			if r.WentLive {
				why += fmt.Sprintf(" It was on air for %s.", r.Uptime.Round(time.Second))
			}
			Notify().Emit(NotificationEvent{Type: "broadcast.stopped", Title: s.name(r.BroadcastID) + " stopped", Body: strings.TrimSpace(why),
				Link: "/broadcasts/" + r.BroadcastID, DedupeKey: r.RunID, Data: map[string]any{"broadcast_id": r.BroadcastID, "run_id": r.RunID, "reason": stopReason}})
		}
		if restart {
			// Not inline: for an agent this hook runs on its event queue,
			// and starting waits for the agent (files to fetch, FFmpeg).
			go func() {
				if _, err := s.Start(r.BroadcastID, "manual", ""); err != nil {
					s.p.Logger.Warn("restart failed", "broadcast_id", r.BroadcastID, "error", err)
				}
			}()
		}
	case r.SourceEOF:
		s.finishRun(r.RunID, r.BroadcastID, broadcast.Stopped, "source_eof", "", r.WentLive, r.Uptime, run.Attempt)
	default:
		msg := r.LastError
		if msg == "" {
			msg = fmt.Sprintf("FFmpeg exited with code %d", r.ExitCode)
			if r.Signal != "" {
				msg = "FFmpeg was terminated (" + r.Signal + ")"
			}
		}
		if gpuFailure(r.RunID, r.BroadcastID, msg) {
			msg += " (the GPU failed: the next attempts run on the CPU)"
			s.p.Logger.Warn("gpu failed; falling back to the cpu", "broadcast_id", r.BroadcastID, "error", r.LastError)
		}
		s.finishRun(r.RunID, r.BroadcastID, broadcast.Failed, "error", msg, r.WentLive, r.Uptime, run.Attempt)
	}
}

// finishRun closes a run and decides the broadcast's next state, scheduling a
// recovery restart when the policy allows it.
type runSnapshot struct{ runID, path string }

type remoteSource struct{ serverID, runID string }

// RemoteSourceRun returns the agent and run that hold a source's connection
// right now, if a broadcast of it runs on an agent that serves previews.
func (s *BroadcastService) RemoteSourceRun(sourceID string) (*RemoteNode, string, bool) {
	s.mu.Lock()
	rs, ok := s.remoteSources[sourceID]
	s.mu.Unlock()
	if !ok {
		// Not started by this process (the panel restarted while the agent
		// kept streaming): look for a run of a broadcast with this source.
		var row struct{ ID, ServerID string }
		_ = facades.Orm().Query().Raw(`SELECT r.id AS id, r.server_id AS server_id FROM broadcast_runs r
			JOIN broadcast_sources bs ON bs.broadcast_id = r.broadcast_id AND bs.role = 'primary'
			WHERE bs.source_id = ? AND r.status IN ('starting','live','reconnecting') AND r.server_id IS NOT NULL AND r.server_id <> ?
			ORDER BY r.started_at DESC LIMIT 1`, sourceID, s.p.LocalServerID()).Scan(&row)
		if row.ID == "" {
			return nil, "", false
		}
		rs = remoteSource{serverID: row.ServerID, runID: row.ID}
	}
	n := Nodes().get(rs.serverID)
	if n == nil || !n.Has(node.FeaturePreview) || !n.IsTracked(rs.runID) {
		if n != nil && !n.IsTracked(rs.runID) {
			s.mu.Lock()
			if s.remoteSources[sourceID] == rs {
				delete(s.remoteSources, sourceID)
			}
			s.mu.Unlock()
		}
		return nil, "", false
	}
	return n, rs.runID, true
}

func (s *BroadcastService) snapshotPath(runID string) string {
	dir := filepath.Join(s.p.MediaRoot, "..", "snapshots")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return ""
	}
	abs, err := filepath.Abs(filepath.Join(dir, runID+".jpg"))
	if err != nil {
		return ""
	}
	return abs
}

// SourceSnapshot returns the latest frame a running local broadcast wrote
// of a source (about one per second), if any.
func (s *BroadcastService) SourceSnapshot(sourceID string) ([]byte, error) {
	s.mu.Lock()
	snap, ok := s.snapshots[sourceID]
	s.mu.Unlock()
	if !ok {
		return nil, ErrNotFound
	}
	b, err := os.ReadFile(snap.path)
	if err != nil {
		return nil, ErrNotFound // not written yet
	}
	return b, nil
}

func (s *BroadcastService) forgetSnapshot(runID string) {
	s.mu.Lock()
	for src, snap := range s.snapshots {
		if snap.runID == runID {
			delete(s.snapshots, src)
			_ = os.Remove(snap.path)
		}
	}
	s.mu.Unlock()
}

func (s *BroadcastService) finishRun(runID, broadcastID string, outcome broadcast.Status, reason, errMsg string,
	wentLive bool, uptime time.Duration, attempt int) {
	IPTVGuard().ReleaseID(runID)
	s.forgetSnapshot(runID)
	var (
		next     broadcast.Status
		delay    time.Duration
		nextTry  int
		policy   models.RecoveryPolicy
		runFinal = string(outcome)
	)
	err := facades.Orm().Transaction(func(tx orm.Query) error {
		var b models.Broadcast
		if err := tx.LockForUpdate().Where("id", broadcastID).First(&b); err != nil || b.ID == "" {
			return ErrNotFound
		}
		policy = b.RecoveryPolicy
		update := map[string]any{"status": runFinal, "ended_at": carbon.NewDateTime(carbon.Now()), "end_reason": reason}
		if errMsg != "" {
			update["error"] = truncate(errMsg, 2000)
		}
		if _, err := tx.Model(&models.BroadcastRun{}).Where("id", runID).Where("ended_at IS NULL").Update(update); err != nil {
			return err
		}

		next = outcome
		if reason == "shutdown" {
			// Streamly restarted, the broadcast did not fail: resume it
			// regardless of its recovery policy, as attempt 1.
			next, delay, nextTry = broadcast.Reconnecting, time.Second, 1
		} else if outcome == broadcast.Failed && policy.Enabled {
			nextTry = attempt + 1
			if wentLive && policy.ResetAfterSecs > 0 && uptime >= time.Duration(policy.ResetAfterSecs)*time.Second {
				nextTry = 2 // it ran long enough: start counting again
			}
			if policy.MaxAttempts == 0 || nextTry <= policy.MaxAttempts {
				next = broadcast.Reconnecting
				delay = broadcast.Backoff(nextTry-1, time.Duration(policy.InitialBackoffSecs)*time.Second,
					time.Duration(policy.MaxBackoffSecs)*time.Second)
			}
		}
		if _, err := tx.Model(&models.Broadcast{}).Where("id", broadcastID).Update("status", string(next)); err != nil {
			return err
		}
		data := map[string]any{"reason": reason}
		if errMsg != "" {
			data["error"] = truncate(errMsg, 500)
		}
		typ := string(next)
		if next == broadcast.Reconnecting {
			data["retry_in_seconds"] = int(delay.Seconds())
			data["attempt"] = nextTry
		}
		return s.event(tx, broadcastID, &runID, typ, b.Status, string(next), data)
	})
	if err != nil {
		s.p.Logger.Error("finish run", "run_id", runID, "error", err)
		return
	}
	s.closeOutputs(runID, outcome == broadcast.Failed, errMsg)
	s.forgetOverlay(runID)
	switch {
	case next == broadcast.Failed:
		Notify().Emit(NotificationEvent{Type: "broadcast.failed", Title: s.name(broadcastID) + " failed",
			Body: errMsg, Link: "/broadcasts/" + broadcastID, DedupeKey: broadcastID,
			Data: map[string]any{"broadcast_id": broadcastID, "run_id": runID, "error": errMsg}})
	case next == broadcast.Reconnecting && nextTry == 2:
		Notify().Emit(NotificationEvent{Type: "broadcast.reconnecting", Title: s.name(broadcastID) + " lost its stream",
			Body: errMsg + " Streamly is retrying.", Link: "/broadcasts/" + broadcastID, DedupeKey: broadcastID,
			Data: map[string]any{"broadcast_id": broadcastID, "run_id": runID, "error": errMsg}})
	}
	s.publishStatus(broadcastID, string(next), &models.BroadcastRun{Model: models.Model{ID: runID}, Status: runFinal})

	if next == broadcast.Reconnecting {
		s.scheduleRecovery(broadcastID, nextTry, delay)
	}
}

func (s *BroadcastService) scheduleRecovery(broadcastID string, attempt int, delay time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t, ok := s.recovery[broadcastID]; ok {
		t.Stop()
	}
	s.recovery[broadcastID] = time.AfterFunc(delay, func() {
		s.mu.Lock()
		delete(s.recovery, broadcastID)
		s.mu.Unlock()
		if _, err := s.start(broadcastID, "recovery", "", attempt); err != nil {
			s.p.Logger.Warn("recovery start failed", "broadcast_id", broadcastID, "attempt", attempt, "error", err)
			s.recoveryStartFailed(broadcastID, attempt, err)
		}
	})
}

// recoveryStartFailed handles a recovery attempt that could not even start
// (its server is offline or full). Without this the broadcast stayed
// "reconnecting" with no run and no timer: Stop said it wasn't running and
// Delete said to stop it first. It tries again while the recovery policy
// allows, then settles as failed.
func (s *BroadcastService) recoveryStartFailed(broadcastID string, attempt int, cause error) {
	var b models.Broadcast
	if err := facades.Orm().Query().Where("id", broadcastID).First(&b); err != nil || b.ID == "" {
		return
	}
	if b.Status != string(broadcast.Reconnecting) || s.hasActiveRun(broadcastID) {
		return // stopped, deleted or started meanwhile
	}
	policy := b.RecoveryPolicy
	next := attempt + 1
	if policy.Enabled && (policy.MaxAttempts == 0 || next <= policy.MaxAttempts) {
		delay := broadcast.Backoff(next-1, time.Duration(policy.InitialBackoffSecs)*time.Second,
			time.Duration(policy.MaxBackoffSecs)*time.Second)
		s.scheduleRecovery(broadcastID, next, delay)
		return
	}
	msg := userMessage(cause)
	err := facades.Orm().Transaction(func(tx orm.Query) error {
		res, err := tx.Model(&models.Broadcast{}).Where("id", broadcastID).Where("status", string(broadcast.Reconnecting)).
			Update("status", string(broadcast.Failed))
		if err != nil || res.RowsAffected == 0 {
			return err
		}
		return s.event(tx, broadcastID, nil, string(broadcast.Failed), string(broadcast.Reconnecting), string(broadcast.Failed),
			map[string]any{"reason": "recovery_failed", "error": truncate(msg, 500), "attempt": attempt})
	})
	if err != nil {
		s.p.Logger.Error("recovery give up", "broadcast_id", broadcastID, "error", err)
		return
	}
	s.publishStatus(broadcastID, string(broadcast.Failed), nil)
	Notify().Emit(NotificationEvent{Type: "broadcast.failed", Title: s.name(broadcastID) + " failed",
		Body: msg, Link: "/broadcasts/" + broadcastID, DedupeKey: broadcastID,
		Data: map[string]any{"broadcast_id": broadcastID, "error": msg}})
}

// hasActiveRun reports whether the broadcast has a run that isn't finished.
func (s *BroadcastService) hasActiveRun(broadcastID string) bool {
	var n int64
	_ = facades.Orm().Query().Raw(`SELECT count(*) FROM broadcast_runs WHERE broadcast_id = ? AND status IN ('starting','live','reconnecting','stopping')`, broadcastID).Scan(&n)
	return n > 0
}

// cancelRecovery stops a pending recovery timer; reports whether one existed.
func (s *BroadcastService) cancelRecovery(broadcastID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, ok := s.recovery[broadcastID]
	if ok {
		t.Stop()
		delete(s.recovery, broadcastID)
	}
	return ok
}

// ---------------------------------------------------------------- reconciliation

// Shutdown stops every FFmpeg process without closing their runs.
func (s *BroadcastService) Shutdown(ctx context.Context) {
	s.shuttingDown.Store(true)
	s.mu.Lock()
	for id, t := range s.recovery {
		t.Stop()
		delete(s.recovery, id)
	}
	s.mu.Unlock()
	// Mark the runs first, synchronously: the process may exit before the
	// exit hooks finish, and the next boot needs to tell a clean shutdown
	// from a crash. The runs stay active so that boot restarts them.
	if active := s.engine().Active(); len(active) > 0 {
		ids := make([]string, 0, len(active))
		for _, a := range active {
			ids = append(ids, a.RunID)
		}
		if _, err := facades.Orm().Query().Exec(`UPDATE broadcast_runs SET end_reason = 'shutdown' WHERE id IN ? AND ended_at IS NULL AND status <> 'stopping'`, ids); err != nil {
			s.p.Logger.Error("mark runs for shutdown", "error", err)
		}
	}
	s.engine().StopAll(ctx)
}

// Reconcile aligns the database, the engine and the processes on this
// machine. At boot (startup=true) every active run without a process here is
// closed and recovered; afterwards only stale ones are.
func (s *BroadcastService) Reconcile(startup bool) {
	engine := s.engine()

	// 1. Orphaned FFmpeg processes: ours (by env marker) but not tracked.
	found, err := process.Scan(LocalNodeID)
	if err == nil {
		for runID, id := range found {
			if engine.IsTracked(runID) {
				continue
			}
			s.p.Logger.Warn("killing orphaned ffmpeg", "run_id", runID, "pid", id.PID)
			if err := process.KillOrphan(id, s.p.StopGrace); err != nil {
				s.p.Logger.Warn("orphan kill failed", "run_id", runID, "error", err)
			}
		}
	}

	// 2. Active runs in the database with no process here.
	var runs []models.BroadcastRun
	q := facades.Orm().Query().Where("status IN ?", []string{"starting", "live", "reconnecting", "stopping"})
	if id := s.p.LocalServerID(); id != "" {
		q = q.Where("(server_id = ? OR server_id IS NULL)", id)
	}
	if !startup {
		q = q.Where("updated_at < ?", time.Now().Add(-30*time.Second))
	}
	if err := q.Find(&runs); err != nil {
		s.p.Logger.Error("reconcile: list runs", "error", err)
		return
	}
	for _, run := range runs {
		if engine.IsTracked(run.ID) {
			continue
		}
		if run.ServerID != nil && *run.ServerID != s.p.LocalServerID() {
			continue // remote runs are handled below
		}
		if run.Status == string(broadcast.Stopping) {
			s.finishRun(run.ID, run.BroadcastID, broadcast.Stopped, "user_stop", "", false, 0, run.Attempt)
			continue
		}
		if run.EndReason != nil && *run.EndReason == "shutdown" {
			s.p.Logger.Info("reconcile: resuming run stopped by shutdown", "run_id", run.ID, "broadcast_id", run.BroadcastID)
			s.finishRun(run.ID, run.BroadcastID, broadcast.Stopped, "shutdown", "", false, 0, 0)
			continue
		}
		s.p.Logger.Warn("reconcile: run lost its process", "run_id", run.ID, "broadcast_id", run.BroadcastID)
		s.finishRun(run.ID, run.BroadcastID, broadcast.Failed, "node_lost", "The FFmpeg process was lost (Streamly restarted or the process was killed).", false, 0, 0)
	}

	// 2b. Remote runs whose server has been gone for more than two minutes.
	var lost []models.BroadcastRun
	_ = facades.Orm().Query().Raw(`SELECT r.* FROM broadcast_runs r JOIN streaming_servers s ON s.id = r.server_id
		WHERE s.kind = 'remote' AND r.status IN ('starting','live','reconnecting','stopping')
		AND (s.last_heartbeat_at IS NULL OR s.last_heartbeat_at < ago(120))`).Scan(&lost)
	for _, run := range lost {
		if Nodes().Connected(deref(run.ServerID)) {
			continue
		}
		s.finishRun(run.ID, run.BroadcastID, broadcast.Failed, "node_lost", "The server running this broadcast stopped reporting.", false, 0, 0)
	}

	// 3. Broadcasts stuck in reconnecting with no timer (e.g. after a restart).
	if startup {
		s.sweepOverlayDirs()
		var stuck []models.Broadcast
		_ = facades.Orm().Query().Where("status", "reconnecting").Find(&stuck)
		for _, b := range stuck {
			s.mu.Lock()
			_, pending := s.recovery[b.ID]
			s.mu.Unlock()
			if !pending {
				s.scheduleRecovery(b.ID, 2, 2*time.Second)
			}
		}
	}
}

// ---------------------------------------------------------------- helpers

func (s *BroadcastService) event(tx orm.Query, broadcastID string, runID *string, typ, from, to string, data map[string]any) error {
	if data == nil {
		data = map[string]any{}
	}
	e := &models.BroadcastEvent{BroadcastID: broadcastID, RunID: runID, Type: typ, FromStatus: optional(from), ToStatus: optional(to), Data: data}
	if err := tx.Create(e); err != nil {
		return err
	}
	s.p.Hub.Publish("broadcast:"+broadcastID, "broadcast.event", e, false)
	PublishOwned("overview", BroadcastOwner(broadcastID), "broadcast.event", e, false)
	return nil
}

func (s *BroadcastService) publishStatus(broadcastID, status string, run *models.BroadcastRun) {
	data := map[string]any{"broadcast_id": broadcastID, "status": status}
	if run != nil {
		data["run"] = map[string]any{"id": run.ID, "status": run.Status, "attempt": run.Attempt}
	}
	s.p.Hub.Publish("broadcast:"+broadcastID, "broadcast.status", data, false)
	PublishOwned("overview", BroadcastOwner(broadcastID), "broadcast.status", data, false)
}

// snapshot records the resolved configuration of a run, without secrets.
func (s *BroadcastService) snapshot(b *models.Broadcast, src *models.Source) map[string]any {
	dests := []map[string]any{}
	for _, bd := range b.Destinations {
		if bd.Destination != nil && bd.Enabled && bd.Destination.Enabled {
			dests = append(dests, map[string]any{"id": bd.DestinationID, "name": bd.Destination.Name,
				"platform": bd.Destination.Platform, "rtmp_url": bd.Destination.RTMPURL})
		}
	}
	return map[string]any{
		"source":       map[string]any{"id": src.ID, "name": src.Name, "type": src.Type, "url": deref(src.URL), "file_path": deref(src.FilePath)},
		"destinations": dests,
		"profile":      map[string]any{"id": b.EncodingProfileID, "name": b.EncodingProfile.Name, "video": b.EncodingProfile.Video, "audio": b.EncodingProfile.Audio},
	}
}

func userMessage(err error) string {
	if err == nil {
		return "Unknown error"
	}
	var ve *ValidationError
	if errors.As(err, &ve) {
		for _, msgs := range ve.Fields {
			if len(msgs) > 0 {
				return msgs[0]
			}
		}
	}
	msg := err.Error()
	if errors.Is(err, ffmpeg.ErrInvalidSpec) {
		msg = strings.TrimPrefix(msg, ffmpeg.ErrInvalidSpec.Error()+": ")
		return "Invalid configuration: " + msg
	}
	return capitalize(msg)
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

// noProxyFor lists the hosts of RTMP(S)/SRT endpoints for FFmpeg's no_proxy.
//
// FFmpeg sends every TLS connection through http_proxy, RTMPS included. While
// publishing, its RTMP client polls the connection with non-blocking reads,
// which block through the proxy's CONNECT tunnel: the encoder froze after a
// few frames and the server (Telegram) closed the connection after ~10 s of
// silence ("End of file"). These addresses are already checked against the
// egress policy before the run starts, like plain RTMP, which never used the
// proxy; the proxy stays in place for HTTP(S) sources.
func noProxyFor(urls []string) string {
	seen := map[string]bool{}
	var hosts []string
	for _, raw := range urls {
		u, err := url.Parse(raw)
		if err != nil || u.Hostname() == "" {
			continue
		}
		switch u.Scheme {
		case "rtmp", "rtmps", "srt":
		default:
			continue
		}
		h := strings.ToLower(u.Hostname())
		if !seen[h] {
			seen[h] = true
			hosts = append(hosts, h)
		}
	}
	return strings.Join(hosts, ",")
}
