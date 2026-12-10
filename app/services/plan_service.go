package services

import (
	"fmt"
	"strings"
	"time"

	"github.com/goravel/framework/support/carbon"

	"streamly/app/facades"
	"streamly/app/models"
)

// Plans limit customer accounts. Staff (AllAccounts) and accounts without a
// plan are not limited, except that a disabled or expired account can't
// start broadcasts. A limit of 0 means unlimited.

type PlanInput struct {
	Name              string `json:"name"`
	Description       string `json:"description"`
	MaxLiveBroadcasts int    `json:"max_live_broadcasts"`
	MaxBroadcasts     int    `json:"max_broadcasts"`
	MaxMembers        int    `json:"max_members"`
	MaxSources        int    `json:"max_sources"`
	MaxDestinations   int    `json:"max_destinations"`
	MaxStorageMB      int    `json:"max_storage_mb"`
	MaxHeight         int    `json:"max_height"`
	MaxBitrateKbps    int    `json:"max_bitrate_kbps"`
	DurationDays      int    `json:"duration_days"`
}

func (in *PlanInput) validate() error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 80 {
		return fieldError("name", "Enter a name up to 80 characters.")
	}
	if len(in.Description) > 500 {
		return fieldError("description", "Keep the description under 500 characters.")
	}
	for field, v := range map[string]int{"max_live_broadcasts": in.MaxLiveBroadcasts, "max_broadcasts": in.MaxBroadcasts,
		"max_sources": in.MaxSources, "max_destinations": in.MaxDestinations, "max_storage_mb": in.MaxStorageMB,
		"max_height": in.MaxHeight, "max_bitrate_kbps": in.MaxBitrateKbps, "duration_days": in.DurationDays, "max_members": in.MaxMembers} {
		if v < 0 || v > 10_000_000 {
			return fieldError(field, "Enter 0 (unlimited) or a positive number.")
		}
	}
	return nil
}

func ListPlans() ([]models.Plan, error) {
	var list []models.Plan
	err := facades.Orm().Query().Order("name").Find(&list)
	return list, err
}

func SavePlan(id string, in PlanInput) (*models.Plan, error) {
	if err := in.validate(); err != nil {
		return nil, err
	}
	p := &models.Plan{}
	if id != "" {
		if err := facades.Orm().Query().Where("id", id).First(p); err != nil || p.ID == "" {
			return nil, ErrNotFound
		}
	} else {
		p.ID = models.NewID()
	}
	p.Name, p.Description = in.Name, in.Description
	p.MaxLiveBroadcasts, p.MaxBroadcasts, p.MaxSources, p.MaxDestinations = in.MaxLiveBroadcasts, in.MaxBroadcasts, in.MaxSources, in.MaxDestinations
	p.MaxStorageMB, p.MaxHeight, p.MaxBitrateKbps, p.DurationDays = in.MaxStorageMB, in.MaxHeight, in.MaxBitrateKbps, in.DurationDays
	p.MaxMembers = in.MaxMembers
	var err error
	if id == "" {
		err = facades.Orm().Query().Create(p)
	} else {
		_, err = facades.Orm().Query().Model(p).Select("*").Update(p)
	}
	if err != nil {
		if strings.Contains(err.Error(), "plans_name_unique") {
			return nil, fieldError("name", "A plan with this name already exists.")
		}
		return nil, err
	}
	return p, nil
}

func DeletePlan(id string) error {
	var n int64
	_ = facades.Orm().Query().Raw(`SELECT count(*) FROM users WHERE plan_id = ? AND deleted_at IS NULL`, id).Scan(&n)
	if n > 0 {
		return &ConflictError{Message: fmt.Sprintf("%d account(s) use this plan. Move them to another plan first.", n)}
	}
	res, err := facades.Orm().Query().Exec(`DELETE FROM plans WHERE id = ?`, id)
	if err == nil && res.RowsAffected == 0 {
		return ErrNotFound
	}
	return err
}

// Usage is what an account uses now, against its plan.
type Usage struct {
	LiveBroadcasts int64 `json:"live_broadcasts"`
	Broadcasts     int64 `json:"broadcasts"`
	Sources        int64 `json:"sources"`
	Destinations   int64 `json:"destinations"`
	StorageBytes   int64 `json:"storage_bytes"`
	Members        int64 `json:"members"` // team members besides the account holder
}

func UsageOf(userID string) Usage {
	var u Usage
	q := facades.Orm().Query()
	_ = q.Raw(`SELECT count(*) FROM broadcast_runs r JOIN broadcasts b ON b.id = r.broadcast_id
		WHERE b.owner_id = ? AND r.status IN ('starting','live','reconnecting','stopping')`, userID).Scan(&u.LiveBroadcasts)
	_ = q.Raw(`SELECT count(*) FROM broadcasts WHERE owner_id = ? AND deleted_at IS NULL AND NOT is_template`, userID).Scan(&u.Broadcasts)
	_ = q.Raw(`SELECT count(*) FROM sources WHERE owner_id = ? AND deleted_at IS NULL`, userID).Scan(&u.Sources)
	_ = q.Raw(`SELECT count(*) FROM destinations WHERE owner_id = ? AND deleted_at IS NULL`, userID).Scan(&u.Destinations)
	_ = q.Raw(`SELECT COALESCE(sum(size_bytes), 0) FROM media_assets WHERE owner_id = ? AND deleted_at IS NULL`, userID).Scan(&u.StorageBytes)
	_ = q.Raw(`SELECT count(*) FROM users WHERE account_id = ? AND id <> ? AND deleted_at IS NULL`, userID, userID).Scan(&u.Members)
	return u
}

// limitsFor returns the account holder and plan that limit userID's
// account (the team's), or nil when nothing does.
func limitsFor(userID string) (*models.User, *models.Plan) {
	if userID == "" {
		return nil, nil
	}
	userID = TenantOf(userID)
	var user models.User
	if err := facades.Orm().Query().With("Plan").Where("id", userID).First(&user); err != nil || user.ID == "" {
		return nil, nil
	}
	if acc, err := AccountOf(userID); err != nil || acc.All {
		return nil, nil
	}
	return &user, user.Plan
}

// CheckCreate refuses a new source, destination or broadcast past the plan.
// kind is "sources", "destinations" or "broadcasts".
func CheckCreate(userID, kind string, adding int) error {
	_, plan := limitsFor(userID)
	if plan == nil {
		return nil
	}
	u := UsageOf(TenantOf(userID))
	limit, used, label := 0, int64(0), kind
	switch kind {
	case "sources":
		limit, used = plan.MaxSources, u.Sources
	case "destinations":
		limit, used = plan.MaxDestinations, u.Destinations
	case "broadcasts":
		limit, used = plan.MaxBroadcasts, u.Broadcasts
	case "members":
		limit, used, label = plan.MaxMembers, u.Members, "team members"
	}
	if limit > 0 && used+int64(adding) > int64(limit) {
		return &ConflictError{Message: fmt.Sprintf("Your plan allows %d %s and you have %d. Delete some or ask for a bigger plan.", limit, label, used)}
	}
	return nil
}

// CheckStorage refuses an upload that would pass the plan's storage.
func CheckStorage(userID string, adding int64) error {
	_, plan := limitsFor(userID)
	if plan == nil || plan.MaxStorageMB <= 0 {
		return nil
	}
	used := UsageOf(TenantOf(userID)).StorageBytes
	limit := int64(plan.MaxStorageMB) << 20
	if used+adding > limit {
		return &ConflictError{Message: fmt.Sprintf("This upload needs %s but your plan has %s free of %s. Delete some media or ask for more space.",
			mb(adding), mb(max(limit-used, 0)), mb(limit))}
	}
	return nil
}

func mb(n int64) string { return fmt.Sprintf("%.0f MB", float64(n)/(1<<20)) }

// CheckStart refuses to start a broadcast whose owner is disabled, expired,
// at their live limit, or asking for more quality than their plan.
func CheckStart(b *models.Broadcast, src *models.Source) error {
	if b.OwnerID == nil {
		return nil
	}
	user, plan := limitsFor(*b.OwnerID)
	if user == nil {
		return nil
	}
	if user.IsDisabled() {
		return &ConflictError{Message: "This account is disabled."}
	}
	if user.IsExpired() {
		return &ConflictError{Message: "This account's plan has expired. Renew it to start broadcasts."}
	}
	if plan == nil {
		return nil
	}
	if plan.MaxLiveBroadcasts > 0 {
		var live int64
		_ = facades.Orm().Query().Raw(`SELECT count(*) FROM broadcast_runs r JOIN broadcasts b ON b.id = r.broadcast_id
			WHERE b.owner_id = ? AND b.id <> ? AND r.status IN ('starting','live','reconnecting','stopping')`, user.ID, b.ID).Scan(&live)
		if live >= int64(plan.MaxLiveBroadcasts) {
			return &ConflictError{Message: fmt.Sprintf("Your plan allows %d broadcasts on air at once. Stop one first.", plan.MaxLiveBroadcasts)}
		}
	}
	if plan.MaxHeight > 0 || plan.MaxBitrateKbps > 0 {
		ids := []string{b.EncodingProfileID}
		for _, d := range b.Destinations {
			if d.Enabled && d.EncodingProfileID != nil {
				ids = append(ids, *d.EncodingProfileID)
			}
		}
		var profiles []models.EncodingProfile
		_ = facades.Orm().Query().Where("id IN ?", ids).Find(&profiles)
		for _, p := range profiles {
			h, kbps := p.Video.Height, p.Video.BitrateKbps
			if p.Video.Encoder == "copy" && src != nil && src.Probe != nil {
				if src.Probe.Video != nil {
					h = src.Probe.Video.Height
				}
				kbps = src.Probe.BitRateKbps
			}
			if plan.MaxHeight > 0 && h > plan.MaxHeight {
				return &ConflictError{Message: fmt.Sprintf("The profile %q outputs %dp; your plan allows up to %dp. Pick a lower profile.", p.Name, h, plan.MaxHeight)}
			}
			if plan.MaxHeight > 0 && h == 0 && p.Video.Encoder != "copy" {
				return &ConflictError{Message: fmt.Sprintf("The profile %q keeps the source size; your plan allows up to %dp. Pick a profile with a fixed size.", p.Name, plan.MaxHeight)}
			}
			if plan.MaxBitrateKbps > 0 && kbps > plan.MaxBitrateKbps {
				return &ConflictError{Message: fmt.Sprintf("The profile %q uses %d kb/s; your plan allows up to %d kb/s. Pick a lower profile.", p.Name, kbps, plan.MaxBitrateKbps)}
			}
		}
	}
	return nil
}

// EnforceAccounts stops broadcasts of accounts that expired or were
// disabled, and warns customers before and when their plan ends. Runs
// every minute.
func EnforceAccounts() {
	notifyExpiry()
	var ids []string
	_ = facades.Orm().Query().Raw(`SELECT DISTINCT b.id FROM broadcast_runs r JOIN broadcasts b ON b.id = r.broadcast_id
		JOIN users u ON u.id = b.owner_id
		WHERE r.status IN ('starting','live','reconnecting') AND (u.disabled_at IS NOT NULL OR u.deleted_at IS NOT NULL
		   OR (u.expires_at IS NOT NULL AND u.expires_at < ?))`, carbon.NewDateTime(carbon.Now())).Pluck("id", &ids)
	for _, id := range ids {
		var owner struct{ OwnerID *string }
		_ = facades.Orm().Query().Raw(`SELECT owner_id FROM broadcasts WHERE id = ?`, id).Scan(&owner)
		if owner.OwnerID != nil {
			if acc, err := AccountOf(*owner.OwnerID); err == nil && acc.All {
				continue // staff accounts never expire their broadcasts
			}
		}
		if err := Broadcasts().Stop(id, ""); err != nil {
			facades.Log().Warning(fmt.Sprintf("stop broadcast %s of an expired account: %v", id, err))
		}
	}
}

// ExtendAccount moves an account's expiry by the plan's duration from now
// (or from the current expiry if still in the future).
func ExtendAccount(user *models.User, days int) *carbon.DateTime {
	if days <= 0 {
		return user.ExpiresAt
	}
	from := time.Now()
	if user.ExpiresAt != nil && user.ExpiresAt.StdTime().After(from) {
		from = user.ExpiresAt.StdTime()
	}
	t := carbon.NewDateTime(carbon.FromStdTime(from.AddDate(0, 0, days)))
	return t
}

// notifyExpiry warns each customer once a day in the 3 days before their
// plan ends, and once when it has ended.
func notifyExpiry() {
	now := time.Now().UTC()
	var rows []struct {
		ID        string
		Name      string
		ExpiresAt time.Time
	}
	_ = facades.Orm().Query().Raw(`SELECT id, name, expires_at FROM users WHERE deleted_at IS NULL AND disabled_at IS NULL
		AND expires_at IS NOT NULL AND expires_at BETWEEN ? AND ?`,
		carbon.NewDateTime(carbon.FromStdTime(now.Add(-24*time.Hour))), carbon.NewDateTime(carbon.FromStdTime(now.Add(72*time.Hour)))).Scan(&rows)
	for _, u := range rows {
		if acc, err := AccountOf(u.ID); err != nil || acc.All {
			continue
		}
		day := u.ExpiresAt.Format("2006-01-02")
		if u.ExpiresAt.After(now) {
			if !facades.Cache().Add("account-expiring:"+u.ID+":"+now.Format("2006-01-02"), "1", 25*time.Hour) {
				continue
			}
			left := u.ExpiresAt.Sub(now)
			when := "tomorrow"
			if left > 36*time.Hour {
				when = fmt.Sprintf("in %d days", int(left.Hours()/24+0.5))
			} else if left < 12*time.Hour {
				when = "today"
			}
			Notify().Emit(NotificationEvent{Type: "account.expiring", Owner: u.ID, Title: "Your Streamly plan ends " + when,
				Body: "It ends on " + day + " (UTC). Renew it to keep your broadcasts running.", Link: "/settings", DedupeKey: u.ID + day})
		} else if facades.Cache().Add("account-expired:"+u.ID+":"+day, "1", 48*time.Hour) {
			Notify().Emit(NotificationEvent{Type: "account.expired", Owner: u.ID, Title: "Your Streamly plan has ended",
				Body: "Your broadcasts were stopped and can't start until the plan is renewed.", Link: "/settings", DedupeKey: u.ID + day})
		}
	}
}
