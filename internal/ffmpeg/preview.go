package ffmpeg

import (
	"fmt"
	"path/filepath"
	"strings"
)

// BuildPreviewArgs turns a source into a light live HLS stream for the
// browser (the Studio background): 640x360, letterboxed to 16:9 like the
// canvas, ~1 s segments, only the last few kept on disk.
// burst enables -readrate_initial_burst (FFmpeg 7+); without it the preview
// paces at real time from the first byte, so the first frame comes a little
// later.
func BuildPreviewArgs(in InputSpec, dir string, burst bool) ([]string, error) {
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, "\x00\n") {
		return nil, fmt.Errorf("%w: preview directory must be absolute", ErrInvalidSpec)
	}
	in.Loop = true // files and playlists keep playing while the Studio is open
	ia, err := inputArgs(in)
	if err != nil {
		return nil, err
	}
	// Live sources start a few segments back (a buffer against the source's
	// own jitter). Reading that backlog as fast as possible made the preview
	// burst ahead and then stall at the live edge; read at real-time speed
	// instead, after a short initial burst so the first frame comes quickly.
	if in.Type != InputFile && in.Type != InputConcat { // files already use -re
		for i, a := range ia {
			if a == "-i" {
				pace := []string{"-readrate", "1"}
				if burst {
					pace = append(pace, "-readrate_initial_burst", "4")
				}
				ia = append(ia[:i:i], append(pace, ia[i:]...)...)
				break
			}
		}
	}
	args := append([]string{"-hide_banner", "-nostdin", "-loglevel", "error"}, ia...)
	args = append(args,
		"-map", "0:v:0", "-map", "0:a:0?",
		"-vf", "scale=640:360:force_original_aspect_ratio=decrease,pad=640:360:(ow-iw)/2:(oh-ih)/2,setsar=1,fps=25",
		"-c:v", "libx264", "-preset", "ultrafast", "-tune", "zerolatency", "-profile:v", "baseline",
		"-b:v", "700k", "-maxrate", "700k", "-bufsize", "700k", "-g", "25", "-keyint_min", "25", "-sc_threshold", "0",
		"-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "64k", "-ac", "2", "-ar", "44100",
		"-f", "hls", "-hls_time", "1", "-hls_list_size", "6",
		"-hls_flags", "delete_segments+omit_endlist+independent_segments+temp_file",
		"-hls_segment_filename", filepath.Join(dir, "seg%05d.ts"),
		filepath.Join(dir, "index.m3u8"),
	)
	return args, nil
}

// BuildTapPreviewArgs turns the MPEG-TS of a source relay (on stdin) into a
// live HLS preview in dir. Video is copied, not re-encoded: it costs next to
// no CPU on a server that is already encoding the broadcast. Audio becomes
// AAC so browsers can play it (IPTV often carries MP2 or AC-3).
func BuildTapPreviewArgs(dir string) ([]string, error) {
	if !filepath.IsAbs(dir) || strings.ContainsAny(dir, "\x00\n") {
		return nil, fmt.Errorf("%w: preview directory must be absolute", ErrInvalidSpec)
	}
	return []string{"-hide_banner", "-loglevel", "error",
		"-fflags", "+genpts+discardcorrupt", "-f", "mpegts", "-i", "pipe:0",
		"-map", "0:v:0", "-map", "0:a:0?",
		"-c:v", "copy", "-c:a", "aac", "-b:a", "64k", "-ac", "2", "-ar", "44100",
		"-f", "hls", "-hls_time", "2", "-hls_list_size", "6",
		"-hls_flags", "delete_segments+omit_endlist+independent_segments+temp_file",
		"-hls_segment_filename", filepath.Join(dir, "seg%05d.ts"),
		filepath.Join(dir, "index.m3u8"),
	}, nil
}
