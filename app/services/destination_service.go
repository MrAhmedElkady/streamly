package services

import (
	"context"
	"errors"
	"strings"

	"streamly/app/facades"
	"streamly/app/models"
	"streamly/app/platform"
	"streamly/internal/security"
)

// Platform presets: the ingest server each service documents. Users can
// still change the URL (Telegram, for example, shows a per-account server).
var DestinationPlatforms = map[string]string{
	"telegram":    "rtmps://dc4-1.rtmp.t.me/s/",
	"youtube":     "rtmp://a.rtmp.youtube.com/live2",
	"facebook":    "rtmps://live-api-s.facebook.com:443/rtmp/",
	"twitch":      "rtmp://live.twitch.tv/app",
	"kick":        "rtmps://fa723fc1b171.global-contribute.live-video.net/app",
	"custom_rtmp": "",
}

type DestinationInput struct {
	Name              string  `json:"name"`
	Platform          string  `json:"platform"`
	RTMPURL           string  `json:"rtmp_url"`
	StreamKey         *string `json:"stream_key"` // nil = keep current; "" = clear
	EncodingProfileID *string `json:"encoding_profile_id"`
	Enabled           *bool   `json:"enabled"`
}

type DestinationService struct{ p *platform.Platform }

func Destinations() *DestinationService { return &DestinationService{p: platform.Get()} }

func (s *DestinationService) apply(ctx context.Context, in DestinationInput, d *models.Destination) error {
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len(in.Name) > 120 {
		return fieldError("name", "Enter a name up to 120 characters.")
	}
	if _, ok := DestinationPlatforms[in.Platform]; !ok {
		return fieldError("platform", "Choose a platform.")
	}
	raw := strings.TrimSpace(in.RTMPURL)
	if raw == "" {
		raw = DestinationPlatforms[in.Platform]
	}
	if len(raw) > 1024 || strings.ContainsAny(raw, "|[] \t\n") {
		return fieldError("rtmp_url", "Enter a valid RTMP server URL.")
	}
	u, err := s.p.Policy.CheckURL(ctx, raw, "rtmp", "rtmps", "srt")
	if err != nil {
		if errors.Is(err, security.ErrBlockedAddress) {
			return fieldError("rtmp_url", "This address points to a private or local network, which isn't allowed.")
		}
		return fieldError("rtmp_url", capitalize(err.Error())+".")
	}
	if u.User != nil {
		return fieldError("rtmp_url", "Put credentials in the stream key field, not in the URL.")
	}
	d.Name, d.Platform, d.RTMPURL = in.Name, in.Platform, u.String()

	if in.StreamKey != nil {
		key := strings.TrimSpace(*in.StreamKey)
		if len(key) > 512 || strings.ContainsAny(key, "|[] \t\n\x00") {
			return fieldError("stream_key", "Stream keys can't contain spaces or | [ ] characters.")
		}
		if key == "" {
			d.StreamKeyCiphertext, d.StreamKeyKeyVersion, d.StreamKeyHint = nil, nil, nil
		} else {
			ct, v, err := Seal(key)
			if err != nil {
				return err
			}
			hint := Hint(key)
			d.StreamKeyCiphertext, d.StreamKeyKeyVersion, d.StreamKeyHint = &ct, &v, &hint
		}
	}
	if in.EncodingProfileID != nil && *in.EncodingProfileID != "" {
		exists, _ := facades.Orm().Query().Model(&models.EncodingProfile{}).Where("id", *in.EncodingProfileID).Exists()
		if !exists {
			return fieldError("encoding_profile_id", "That encoding profile doesn't exist.")
		}
		d.EncodingProfileID = in.EncodingProfileID
	} else if in.EncodingProfileID != nil {
		d.EncodingProfileID = nil
	}
	if in.Enabled != nil {
		d.Enabled = *in.Enabled
	}
	return nil
}

func (s *DestinationService) Create(ctx context.Context, in DestinationInput, userID string) (*models.Destination, error) {
	d := &models.Destination{Model: models.Model{ID: models.NewID()}, Enabled: true, HealthStatus: "unknown", CreatedBy: &userID}
	if err := s.apply(ctx, in, d); err != nil {
		return nil, err
	}
	return d, facades.Orm().Query().Create(d)
}

func (s *DestinationService) Update(ctx context.Context, id string, in DestinationInput) (*models.Destination, error) {
	d, err := s.Find(id)
	if err != nil {
		return nil, err
	}
	if err := s.apply(ctx, in, d); err != nil {
		return nil, err
	}
	_, err = facades.Orm().Query().Model(d).Select("*").Update(d)
	return d, err
}

func (s *DestinationService) Find(id string) (*models.Destination, error) {
	var d models.Destination
	if err := facades.Orm().Query().Where("id", id).First(&d); err != nil || d.ID == "" {
		return nil, ErrNotFound
	}
	return &d, nil
}

func (s *DestinationService) Delete(id string) error {
	d, err := s.Find(id)
	if err != nil {
		return err
	}
	inUse, err := facades.Orm().Query().Table("broadcast_destinations").
		Join("JOIN broadcasts b ON b.id = broadcast_destinations.broadcast_id AND b.deleted_at IS NULL").
		Where("broadcast_destinations.destination_id", id).Exists()
	if err != nil {
		return err
	}
	if inUse {
		return &ConflictError{Message: "This destination is used by a broadcast. Remove it from those broadcasts first."}
	}
	_, err = facades.Orm().Query().Delete(d)
	return err
}

// OutputURL is the full ingest URL with the stream key. Never log or return it.
func (s *DestinationService) OutputURL(d *models.Destination) (url string, key string, err error) {
	if d.StreamKeyCiphertext != nil && d.StreamKeyKeyVersion != nil {
		if key, err = Open(*d.StreamKeyCiphertext, *d.StreamKeyKeyVersion); err != nil {
			return "", "", err
		}
	}
	if key == "" {
		return d.RTMPURL, "", nil
	}
	if strings.HasSuffix(d.RTMPURL, "/") {
		return d.RTMPURL + key, key, nil
	}
	return d.RTMPURL + "/" + key, key, nil
}

func DestinationResource(d *models.Destination) map[string]any {
	return map[string]any{
		"id": d.ID, "name": d.Name, "platform": d.Platform, "rtmp_url": d.RTMPURL,
		"has_stream_key": d.StreamKeyCiphertext != nil, "stream_key_hint": d.StreamKeyHint,
		"encoding_profile_id": d.EncodingProfileID, "enabled": d.Enabled, "health_status": d.HealthStatus,
		"last_error": d.LastError, "last_error_at": d.LastErrorAt, "created_at": d.CreatedAt, "updated_at": d.UpdatedAt,
	}
}
