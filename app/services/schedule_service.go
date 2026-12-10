package services

import (
	"errors"
	"fmt"
	"github.com/goravel/framework/contracts/database/orm"
	"strings"
	"time"

	"github.com/goravel/framework/support/carbon"
	"github.com/teambition/rrule-go"

	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/platform"
	"streamly/internal/broadcast"
)

// A schedule that was due while Streamly was down is skipped if it is
// older than this, instead of starting a show hours late.
const missedGrace = 10 * time.Minute

type ScheduleInput struct {
	BroadcastID string `json:"broadcast_id"`
	Kind        string `json:"kind"`      // once | recurring
	Timezone    string `json:"timezone"`  // IANA
	StartsAt    string `json:"starts_at"` // local wall time "2026-12-09T20:00" in Timezone
	// RRule without DTSTART, e.g. "FREQ=WEEKLY;BYDAY=MO,WE,FR" or "FREQ=DAILY".
	RRule           string `json:"rrule"`
	DurationSeconds *int   `json:"duration_seconds"`
	Enabled         *bool  `json:"enabled"`
}

type ScheduleService struct{ p *platform.Platform }

func Schedules() *ScheduleService { return &ScheduleService{p: platform.Get()} }

// parse returns the first start (UTC) and the rule (nil for once).
func parseSchedule(in ScheduleInput) (time.Time, *rrule.RRule, error) {
	loc, err := time.LoadLocation(in.Timezone)
	if err != nil || in.Timezone == "" {
		return time.Time{}, nil, fieldError("timezone", "Choose a time zone.")
	}
	start, err := time.ParseInLocation("2006-01-02T15:04", in.StartsAt, loc)
	if err != nil {
		return time.Time{}, nil, fieldError("starts_at", "Enter a start date and time.")
	}
	if in.Kind == "once" {
		return start.UTC(), nil, nil
	}
	if in.Kind != "recurring" {
		return time.Time{}, nil, fieldError("kind", "Choose once or recurring.")
	}
	raw := strings.TrimPrefix(strings.TrimSpace(in.RRule), "RRULE:")
	if raw == "" || strings.Contains(strings.ToUpper(raw), "DTSTART") || len(raw) > 300 {
		return time.Time{}, nil, fieldError("rrule", "Choose how often it repeats.")
	}
	opt, err := rrule.StrToROption(raw)
	if err != nil {
		return time.Time{}, nil, fieldError("rrule", "That repeat rule isn't valid.")
	}
	if opt.Freq == rrule.SECONDLY || opt.Freq == rrule.MINUTELY {
		return time.Time{}, nil, fieldError("rrule", "Repeat at most hourly.")
	}
	opt.Dtstart = start // in loc: occurrences keep wall-clock time across DST
	r, err := rrule.NewRRule(*opt)
	if err != nil {
		return time.Time{}, nil, fieldError("rrule", "That repeat rule isn't valid.")
	}
	return start.UTC(), r, nil
}

// nextAfter returns the next occurrence strictly after t (nil = none).
func nextAfter(first time.Time, r *rrule.RRule, t time.Time) *time.Time {
	if r == nil {
		if first.After(t) {
			return &first
		}
		return nil
	}
	n := r.After(t, false)
	if n.IsZero() {
		return nil
	}
	n = n.UTC()
	return &n
}

func (s *ScheduleService) Save(id string, in ScheduleInput, userID string) (*models.BroadcastSchedule, error) {
	if ok, _ := facades.Orm().Query().Model(&models.Broadcast{}).Where("id", in.BroadcastID).Exists(); !ok {
		return nil, fieldError("broadcast_id", "Choose a broadcast.")
	}
	if in.DurationSeconds != nil && (*in.DurationSeconds < 60 || *in.DurationSeconds > 7*24*3600) {
		return nil, fieldError("duration_seconds", "Duration must be between 1 minute and 7 days.")
	}
	first, rule, err := parseSchedule(in)
	if err != nil {
		return nil, err
	}
	next := nextAfter(first, rule, time.Now().Add(-time.Second))
	if in.Kind == "once" && next == nil {
		return nil, fieldError("starts_at", "Pick a time in the future.")
	}
	sc := &models.BroadcastSchedule{}
	if id != "" {
		if err := facades.Orm().Query().Where("id", id).First(sc); err != nil || sc.ID == "" {
			return nil, ErrNotFound
		}
	} else {
		sc.ID, sc.Enabled, sc.CreatedBy = models.NewID(), true, &userID
	}
	sc.BroadcastID, sc.Kind, sc.Timezone = in.BroadcastID, in.Kind, in.Timezone
	sc.StartsAt = carbon.NewDateTime(carbon.FromStdTime(first))
	sc.RRule = nil
	if rule != nil {
		r := strings.TrimPrefix(strings.TrimSpace(in.RRule), "RRULE:")
		sc.RRule = &r
	}
	sc.DurationSeconds = in.DurationSeconds
	if in.Enabled != nil {
		sc.Enabled = *in.Enabled
	}
	sc.NextRunAt = nil
	if next != nil {
		sc.NextRunAt = carbon.NewDateTime(carbon.FromStdTime(*next))
	}
	q := facades.Orm().Query()
	if id == "" {
		err = q.Create(sc)
	} else {
		_, err = q.Model(sc).Select("*").Update(sc)
	}
	if err != nil {
		return nil, err
	}
	s.refreshBroadcastStatus(in.BroadcastID)
	return sc, nil
}

func (s *ScheduleService) Delete(id string) error {
	var sc models.BroadcastSchedule
	if err := facades.Orm().Query().Where("id", id).First(&sc); err != nil || sc.ID == "" {
		return ErrNotFound
	}
	if _, err := facades.Orm().Query().Exec(`DELETE FROM broadcast_schedules WHERE id = ?`, id); err != nil {
		return err
	}
	s.refreshBroadcastStatus(sc.BroadcastID)
	return nil
}

// refreshBroadcastStatus shows "scheduled" for an idle broadcast with an
// upcoming schedule, and drops back to "stopped" when there is none.
func (s *ScheduleService) refreshBroadcastStatus(broadcastID string) {
	var b models.Broadcast
	if err := facades.Orm().Query().Where("id", broadcastID).First(&b); err != nil || b.ID == "" {
		return
	}
	st := broadcast.Status(b.Status)
	if st.IsActive() {
		return
	}
	var upcoming int64
	_ = facades.Orm().Query().Raw(`SELECT count(*) FROM broadcast_schedules WHERE broadcast_id = ? AND enabled AND next_run_at IS NOT NULL`, broadcastID).Scan(&upcoming)
	next := st
	if upcoming > 0 && (st == broadcast.Draft || st == broadcast.Stopped || st == broadcast.Failed) {
		next = broadcast.Scheduled
	} else if upcoming == 0 && st == broadcast.Scheduled {
		next = broadcast.Stopped
	}
	if next != st {
		_, _ = facades.Orm().Query().Model(&models.Broadcast{}).Where("id", broadcastID).Update("status", string(next))
		PublishOwned("overview", BroadcastOwner(broadcastID), "broadcast.status", map[string]any{"broadcast_id": broadcastID, "status": string(next)}, false)
	}
}

type dueSchedule struct {
	ID              string
	BroadcastID     string
	Kind            string
	Timezone        string
	StartsAt        time.Time
	Rrule           *string
	DurationSeconds *int
	NextRunAt       time.Time
}

// Tick starts due schedules and stops scheduled endings. Due rows are read
// and cleared in one write transaction (SQLite runs those one at a time), so
// an occurrence is claimed exactly once; the active-run unique index guards
// the rest.
func (s *ScheduleService) Tick() {
	var due []dueSchedule
	err := facades.Orm().Transaction(func(tx orm.Query) error {
		if err := tx.Raw(`SELECT id, broadcast_id, kind, timezone, starts_at, rrule, duration_seconds, next_run_at
			FROM broadcast_schedules WHERE enabled AND next_run_at <= now()
			ORDER BY next_run_at LIMIT 20`).Scan(&due); err != nil {
			return err
		}
		for _, d := range due {
			if _, err := tx.Exec(`UPDATE broadcast_schedules SET last_triggered_at = now(), next_run_at = NULL, updated_at = now() WHERE id = ?`, d.ID); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		due = nil
		s.p.Logger.Error("schedule tick", "error", err)
	}
	for _, d := range due {
		s.fire(d)
	}

	var stops []struct {
		ID          string
		BroadcastID string
	}
	_ = facades.Orm().Query().Raw(`UPDATE broadcast_schedules SET stop_at = NULL WHERE stop_at <= now() RETURNING id, broadcast_id`).Scan(&stops)
	for _, st := range stops {
		bs := Broadcasts()
		bs.SetStopReason(st.BroadcastID, "schedule_end")
		if err := bs.Stop(st.BroadcastID, ""); err != nil && !errors.Is(err, ErrConflict) {
			s.p.Logger.Warn("scheduled stop failed", "schedule_id", st.ID, "error", err)
		}
	}
}

func (s *ScheduleService) fire(d dueSchedule) {
	// Advance first, so a failing start never loops on the same occurrence.
	in := ScheduleInput{Kind: d.Kind, Timezone: d.Timezone, StartsAt: d.StartsAt.In(mustLoc(d.Timezone)).Format("2006-01-02T15:04")}
	if d.Rrule != nil {
		in.RRule = *d.Rrule
	}
	if first, rule, err := parseSchedule(in); err == nil {
		if next := nextAfter(first, rule, time.Now()); next != nil {
			_, _ = facades.Orm().Query().Exec(`UPDATE broadcast_schedules SET next_run_at = ? WHERE id = ?`, *next, d.ID)
		}
	}
	defer s.refreshBroadcastStatus(d.BroadcastID)

	if time.Since(d.NextRunAt) > missedGrace {
		s.p.Logger.Warn("skipping missed schedule", "schedule_id", d.ID, "due", d.NextRunAt)
		return
	}
	name := Broadcasts().name(d.BroadcastID)
	if _, err := Broadcasts().Start(d.BroadcastID, "schedule", ""); err != nil {
		s.p.Logger.Warn("scheduled start failed", "schedule_id", d.ID, "error", err)
		Notify().Emit(NotificationEvent{Type: "broadcast.failed", Title: name + " couldn't start on schedule", Body: userMessage(err),
			Link: "/broadcasts/" + d.BroadcastID, DedupeKey: d.BroadcastID, Data: map[string]any{"broadcast_id": d.BroadcastID, "schedule_id": d.ID}})
		return
	}
	if d.DurationSeconds != nil {
		_, _ = facades.Orm().Query().Exec(`UPDATE broadcast_schedules SET stop_at = now_plus(?) WHERE id = ?`, *d.DurationSeconds, d.ID)
	}
	Notify().Emit(NotificationEvent{Type: "schedule.starting", Title: name + " is starting on schedule", Link: "/broadcasts/" + d.BroadcastID,
		DedupeKey: d.ID, Data: map[string]any{"broadcast_id": d.BroadcastID, "schedule_id": d.ID}})
}

func mustLoc(tz string) *time.Location {
	if l, err := time.LoadLocation(tz); err == nil {
		return l
	}
	return time.UTC
}

// Occurrence is one planned start for the calendar.
type Occurrence struct {
	ScheduleID    string     `json:"schedule_id"`
	BroadcastID   string     `json:"broadcast_id"`
	BroadcastName string     `json:"broadcast_name"`
	Start         time.Time  `json:"start"`
	End           *time.Time `json:"end,omitempty"`
	Recurring     bool       `json:"recurring"`
	Enabled       bool       `json:"enabled"`
}

// Occurrences expands every schedule between from and to (max 62 days).
func (s *ScheduleService) Occurrences(acc Account, from, to time.Time) ([]Occurrence, error) {
	if to.Sub(from) > 62*24*time.Hour {
		to = from.Add(62 * 24 * time.Hour)
	}
	var rows []struct {
		models.BroadcastSchedule
		BroadcastName string
	}
	cond, args := acc.SQL("b.owner_id")
	if err := facades.Orm().Query().Raw(`SELECT s.*, b.name AS broadcast_name FROM broadcast_schedules s
		JOIN broadcasts b ON b.id = s.broadcast_id AND b.deleted_at IS NULL`+cond, args...).Scan(&rows); err != nil {
		return nil, err
	}
	out := []Occurrence{}
	for _, r := range rows {
		loc := mustLoc(r.Timezone)
		in := ScheduleInput{Kind: r.Kind, Timezone: r.Timezone, StartsAt: r.StartsAt.StdTime().In(loc).Format("2006-01-02T15:04")}
		if r.RRule != nil {
			in.RRule = *r.RRule
		}
		first, rule, err := parseSchedule(in)
		if err != nil {
			continue
		}
		var starts []time.Time
		if rule == nil {
			if !first.Before(from) && first.Before(to) {
				starts = []time.Time{first}
			}
		} else {
			starts = rule.Between(from, to, true)
			if len(starts) > 500 {
				starts = starts[:500]
			}
		}
		for _, st := range starts {
			o := Occurrence{ScheduleID: r.ID, BroadcastID: r.BroadcastID, BroadcastName: r.BroadcastName, Start: st.UTC(), Recurring: rule != nil, Enabled: r.Enabled}
			if r.DurationSeconds != nil {
				e := st.Add(time.Duration(*r.DurationSeconds) * time.Second).UTC()
				o.End = &e
			}
			out = append(out, o)
		}
	}
	return out, nil
}

func ScheduleResource(sc *models.BroadcastSchedule) map[string]any {
	loc := mustLoc(sc.Timezone)
	local := ""
	if sc.StartsAt != nil {
		local = sc.StartsAt.StdTime().In(loc).Format("2006-01-02T15:04")
	}
	return map[string]any{"id": sc.ID, "broadcast_id": sc.BroadcastID, "kind": sc.Kind, "timezone": sc.Timezone,
		"starts_at": local, "rrule": sc.RRule, "duration_seconds": sc.DurationSeconds, "next_run_at": sc.NextRunAt,
		"last_triggered_at": sc.LastTriggeredAt, "enabled": sc.Enabled, "describe": describeSchedule(sc, local)}
}

func describeSchedule(sc *models.BroadcastSchedule, local string) string {
	if sc.Kind == "once" {
		return "Once, " + strings.Replace(local, "T", " at ", 1) + " (" + sc.Timezone + ")"
	}
	r := ""
	if sc.RRule != nil {
		r = *sc.RRule
	}
	at := local
	if len(local) >= 16 {
		at = local[11:16]
	}
	switch {
	case strings.Contains(r, "FREQ=DAILY"):
		return fmt.Sprintf("Every day at %s (%s)", at, sc.Timezone)
	case strings.Contains(r, "FREQ=WEEKLY") && strings.Contains(r, "BYDAY="):
		days := r[strings.Index(r, "BYDAY=")+6:]
		if i := strings.Index(days, ";"); i >= 0 {
			days = days[:i]
		}
		return fmt.Sprintf("Weekly on %s at %s (%s)", days, at, sc.Timezone)
	case strings.Contains(r, "FREQ=WEEKLY"):
		return fmt.Sprintf("Every week at %s (%s)", at, sc.Timezone)
	case strings.Contains(r, "FREQ=HOURLY"):
		return "Every hour from " + at
	}
	return "Repeats: " + r
}
