package services

import (
	"encoding/json"
	"strings"
	"time"

	"streamly/app/facades"
	"streamly/app/models"
)

// Settings categories. Each has a typed shape with defaults; unknown keys
// are rejected so stored settings always match the code.

type GeneralSettings struct {
	InstanceName string `json:"instance_name"`
	Timezone     string `json:"timezone"`
}

type BroadcastDefaults struct {
	EncodingProfileID string                `json:"encoding_profile_id"`
	OutputStrategy    string                `json:"output_strategy"`
	OverlayTemplateID string                `json:"overlay_template_id"`
	Recovery          models.RecoveryPolicy `json:"recovery"`
}

type BrandingSettings struct {
	Accent string `json:"accent"` // default accent for new users
}

var settingDefaults = map[string]func() any{
	"general":            func() any { return GeneralSettings{InstanceName: "Streamly", Timezone: "UTC"} },
	"broadcast_defaults": func() any { return BroadcastDefaults{OutputStrategy: "auto", Recovery: models.DefaultRecoveryPolicy()} },
	"branding":           func() any { return BrandingSettings{Accent: "signal"} },
	"hardware":           func() any { return defaultHardware() },
}

// Settings returns every category, stored values over defaults.
func Settings() map[string]any {
	out := map[string]any{}
	for key, def := range settingDefaults {
		out[key] = loadSetting(key, def())
	}
	return out
}

func loadSetting(key string, into any) any {
	var raw string
	_ = facades.Orm().Query().Raw(`SELECT value FROM system_settings WHERE key = ?`, key).Scan(&raw)
	if raw != "" {
		_ = json.Unmarshal([]byte(raw), into)
	}
	return into
}

func GetBroadcastDefaults() BroadcastDefaults {
	d := BroadcastDefaults{OutputStrategy: "auto", Recovery: models.DefaultRecoveryPolicy()}
	loadSetting("broadcast_defaults", &d)
	return d
}

func SaveSetting(key string, raw json.RawMessage, userID string) (any, error) {
	def, ok := settingDefaults[key]
	if !ok {
		return nil, ErrNotFound
	}
	v := def()
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	switch t := v.(type) {
	case GeneralSettings:
		if err := dec.Decode(&t); err != nil {
			return nil, fieldError("value", "Settings are malformed.")
		}
		t.InstanceName = strings.TrimSpace(t.InstanceName)
		if t.InstanceName == "" || len(t.InstanceName) > 60 {
			return nil, fieldError("instance_name", "Enter a name up to 60 characters.")
		}
		if _, err := time.LoadLocation(t.Timezone); err != nil || t.Timezone == "" {
			return nil, fieldError("timezone", "Choose a time zone.")
		}
		v = t
	case BroadcastDefaults:
		if err := dec.Decode(&t); err != nil {
			return nil, fieldError("value", "Settings are malformed.")
		}
		if t.EncodingProfileID != "" {
			if ok, _ := facades.Orm().Query().Model(&models.EncodingProfile{}).Where("id", t.EncodingProfileID).Exists(); !ok {
				return nil, fieldError("encoding_profile_id", "That profile doesn't exist.")
			}
		}
		if t.OverlayTemplateID != "" {
			if ok, _ := facades.Orm().Query().Model(&models.OverlayTemplate{}).Where("id", t.OverlayTemplateID).Exists(); !ok {
				return nil, fieldError("overlay_template_id", "That overlay doesn't exist.")
			}
		}
		if t.OutputStrategy != "auto" && t.OutputStrategy != "tee" && t.OutputStrategy != "fanout" {
			return nil, fieldError("output_strategy", "Choose auto, tee or fan-out.")
		}
		r := t.Recovery
		if r.MaxAttempts < 0 || r.MaxAttempts > 1000 || r.InitialBackoffSecs < 1 || r.MaxBackoffSecs < r.InitialBackoffSecs || r.MaxBackoffSecs > 3600 {
			return nil, fieldError("recovery", "Recovery settings are out of range.")
		}
		v = t
	case HardwareSettings:
		if err := dec.Decode(&t); err != nil {
			return nil, fieldError("value", "Settings are malformed.")
		}
		if t.VAAPIDevice == "" {
			t.VAAPIDevice = defaultHardware().VAAPIDevice
		}
		if err := validateHardware(t); err != nil {
			return nil, err
		}
		v = t
	case BrandingSettings:
		if err := dec.Decode(&t); err != nil {
			return nil, fieldError("value", "Settings are malformed.")
		}
		switch t.Accent {
		case "signal", "teal", "violet", "amber", "slate":
		default:
			return nil, fieldError("accent", "Choose one of the accent colors.")
		}
		v = t
	}
	b, _ := json.Marshal(v)
	_, err := facades.Orm().Query().Exec(`INSERT INTO system_settings (key, value, updated_by, updated_at) VALUES (?, ?, ?, now())
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value, updated_by = EXCLUDED.updated_by, updated_at = now()`, key, string(b), userID)
	return v, err
}

// ---- broadcast export / import

// ExportedBroadcast refers to other objects by name so a file moves between
// installations. Secrets (source URLs with tokens, stream keys) are never
// exported.
type ExportedBroadcast struct {
	Name           string                `json:"name"`
	Description    string                `json:"description"`
	Profile        string                `json:"encoding_profile"`
	PrimarySource  string                `json:"primary_source"`
	Fallbacks      []string              `json:"fallback_sources"`
	Destinations   []string              `json:"destinations"`
	OutputStrategy string                `json:"output_strategy"`
	Overlay        string                `json:"overlay,omitempty"`
	Recovery       models.RecoveryPolicy `json:"recovery_policy"`
}

type ExportFile struct {
	Format     string              `json:"format"` // "streamly.broadcasts/v1"
	ExportedAt time.Time           `json:"exported_at"`
	Broadcasts []ExportedBroadcast `json:"broadcasts"`
}

func ExportBroadcasts(acc Account) (*ExportFile, error) {
	var list []models.Broadcast
	if err := acc.Scope(facades.Orm().Query(), "owner_id").With("EncodingProfile").With("Sources.Source").With("Destinations.Destination").Order("name").Find(&list); err != nil {
		return nil, err
	}
	out := &ExportFile{Format: "streamly.broadcasts/v1", ExportedAt: time.Now().UTC(), Broadcasts: []ExportedBroadcast{}}
	for _, b := range list {
		e := ExportedBroadcast{Name: b.Name, Description: b.Description, OutputStrategy: b.OutputStrategy, Recovery: b.RecoveryPolicy,
			Fallbacks: []string{}, Destinations: []string{}}
		if b.EncodingProfile != nil {
			e.Profile = b.EncodingProfile.Name
		}
		for _, s := range b.Sources {
			if s.Source == nil {
				continue
			}
			if s.Role == "primary" {
				e.PrimarySource = s.Source.Name
			} else {
				e.Fallbacks = append(e.Fallbacks, s.Source.Name)
			}
		}
		for _, d := range b.Destinations {
			if d.Destination != nil {
				e.Destinations = append(e.Destinations, d.Destination.Name)
			}
		}
		if b.OverlayTemplateID != nil {
			var name string
			_ = facades.Orm().Query().Raw(`SELECT name FROM overlay_templates WHERE id = ?`, *b.OverlayTemplateID).Scan(&name)
			e.Overlay = name
		}
		out.Broadcasts = append(out.Broadcasts, e)
	}
	return out, nil
}

type ImportResult struct {
	Name    string `json:"name"`
	Created bool   `json:"created"`
	ID      string `json:"id,omitempty"`
	Error   string `json:"error,omitempty"`
}

func lookupID(acc Account, table, name string) string {
	var id string
	cond, args := "", []any{name}
	if table != "encoding_profiles" {
		c, a := acc.SQL("owner_id")
		cond, args = c, append(args, a...)
	}
	_ = facades.Orm().Query().Raw(`SELECT id FROM `+table+` WHERE name = ? AND (`+deletedClause(table)+`)`+cond+` ORDER BY created_at LIMIT 1`, args...).Scan(&id)
	return id
}

func deletedClause(table string) string {
	if table == "encoding_profiles" {
		return "true"
	}
	return "deleted_at IS NULL"
}

// ImportBroadcasts creates broadcasts from a file, matching sources,
// destinations, profiles and overlays by name in this installation.
func ImportBroadcasts(acc Account, f ExportFile, userID string) ([]ImportResult, error) {
	if f.Format != "streamly.broadcasts/v1" {
		return nil, fieldError("format", "This isn't a Streamly broadcast export.")
	}
	if len(f.Broadcasts) > 200 {
		return nil, fieldError("broadcasts", "Import at most 200 broadcasts at a time.")
	}
	var results []ImportResult
	for _, e := range f.Broadcasts {
		res := ImportResult{Name: e.Name}
		in := BroadcastInput{Name: e.Name, Description: e.Description, OutputStrategy: e.OutputStrategy, RecoveryPolicy: &e.Recovery, Account: acc}
		missing := []string{}
		if in.EncodingProfileID = lookupID(acc, "encoding_profiles", e.Profile); in.EncodingProfileID == "" {
			missing = append(missing, "profile "+e.Profile)
		}
		if in.PrimarySourceID = lookupID(acc, "sources", e.PrimarySource); in.PrimarySourceID == "" {
			missing = append(missing, "source "+e.PrimarySource)
		}
		for _, n := range e.Fallbacks {
			if id := lookupID(acc, "sources", n); id != "" {
				in.FallbackSourceIDs = append(in.FallbackSourceIDs, id)
			} else {
				missing = append(missing, "source "+n)
			}
		}
		for _, n := range e.Destinations {
			if id := lookupID(acc, "destinations", n); id != "" {
				in.DestinationIDs = append(in.DestinationIDs, id)
			} else {
				missing = append(missing, "destination "+n)
			}
		}
		if e.Overlay != "" {
			if id := lookupID(acc, "overlay_templates", e.Overlay); id != "" {
				in.OverlayTemplateID = &id
			} else {
				missing = append(missing, "overlay "+e.Overlay)
			}
		}
		if len(missing) > 0 {
			res.Error = "Not found here: " + strings.Join(missing, ", ")
			results = append(results, res)
			continue
		}
		b, err := Broadcasts().Create(in, userID)
		if err != nil {
			res.Error = userMessage(err)
		} else {
			res.Created, res.ID = true, b.ID
		}
		results = append(results, res)
	}
	return results, nil
}
