package seeders

import (
	"encoding/json"

	"streamly/app/facades"
	"streamly/app/models"
	"streamly/internal/ffmpeg"
)

// EncodingProfilesSeeder upserts the built-in output profiles.
type EncodingProfilesSeeder struct{}

func (s *EncodingProfilesSeeder) Signature() string { return "EncodingProfilesSeeder" }

func SystemProfiles() map[string]ffmpeg.EncodingProfile {
	p1080 := ffmpeg.DefaultProfile()

	p720 := ffmpeg.DefaultProfile()
	p720.Video.Width, p720.Video.Height = 1280, 720
	p720.Video.BitrateKbps, p720.Video.MaxrateKbps, p720.Video.BufsizeKbps = 2500, 2500, 5000

	p720p60 := p720
	p720p60.Video.FPS = 60
	p720p60.Video.BitrateKbps, p720p60.Video.MaxrateKbps, p720p60.Video.BufsizeKbps = 4000, 4000, 8000

	p480 := ffmpeg.DefaultProfile()
	p480.Video.Width, p480.Video.Height = 854, 480
	p480.Video.Profile = "main"
	p480.Video.BitrateKbps, p480.Video.MaxrateKbps, p480.Video.BufsizeKbps = 1200, 1200, 2400
	p480.Audio.BitrateKbps = 96

	passthrough := ffmpeg.EncodingProfile{Video: ffmpeg.VideoProfile{Encoder: "copy"}, Audio: ffmpeg.AudioProfile{Encoder: "copy"}}

	return map[string]ffmpeg.EncodingProfile{
		"1080p 30fps (4.5 Mbps)":     p1080,
		"720p 30fps (2.5 Mbps)":      p720,
		"720p 60fps (4 Mbps)":        p720p60,
		"480p 30fps (1.2 Mbps)":      p480,
		"Passthrough (no re-encode)": passthrough,
	}
}

func (s *EncodingProfilesSeeder) Run() error {
	for name, p := range SystemProfiles() {
		video, _ := json.Marshal(p.Video)
		audio, _ := json.Marshal(p.Audio)
		if _, err := facades.Orm().Query().Exec(
			`INSERT INTO encoding_profiles (id, name, is_system, video, audio) VALUES (?, ?, true, ?::jsonb, ?::jsonb)
			 ON CONFLICT (name) DO UPDATE SET video = EXCLUDED.video, audio = EXCLUDED.audio, is_system = true, updated_at = now()`,
			models.NewID(), name, string(video), string(audio),
		); err != nil {
			return err
		}
	}
	return nil
}
