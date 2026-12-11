package ffmpeg

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// GPU acceleration: Streamly profiles are written for the CPU encoders
// (libx264/libx265). With acceleration on, the same profile runs on the
// GPU's encoder (NVENC, Quick Sync, VAAPI, AMF) at the same size, frame
// rate and bitrate, and the source can be decoded on the GPU too.

// Accelerators in the order "auto" picks them.
var Accelerators = []string{"nvenc", "qsv", "vaapi", "amf"}

// DecoderFor is the -hwaccel matching an encoder family ("" = none).
func DecoderFor(kind string) string {
	switch kind {
	case "nvenc":
		return "cuda"
	case "qsv", "vaapi":
		return kind
	}
	return ""
}

// PickAccelerator resolves a setting ("off", "auto" or a family) against
// what this machine verified it can encode. It returns "" for the CPU.
func PickAccelerator(setting string, caps *Capabilities) string {
	if caps == nil || setting == "" || setting == "off" {
		return ""
	}
	usable := func(kind string) bool { return caps.HasEncoder("h264_" + kind) }
	if setting == "auto" {
		for _, k := range Accelerators {
			if usable(k) {
				return k
			}
		}
		return ""
	}
	if usable(setting) {
		return setting
	}
	return ""
}

// Accelerate moves a CPU profile onto the GPU encoder family kind. Profiles
// that copy video or already name an encoder other than x264/x265 are left
// as they are.
func Accelerate(p EncodingProfile, kind string) EncodingProfile {
	if kind == "" {
		return p
	}
	switch p.Video.Encoder {
	case "libx264":
		p.Video.Encoder = "h264_" + kind
	case "libx265":
		p.Video.Encoder = "hevc_" + kind
	}
	return p
}

// GPUInfo describes a graphics card Streamly can see.
type GPUInfo struct {
	Vendor string `json:"vendor"` // nvidia, intel/amd (render node)
	Name   string `json:"name"`
	Driver string `json:"driver,omitempty"`
	MemMB  int    `json:"memory_mb,omitempty"`
	Device string `json:"device,omitempty"` // /dev/dri/renderD128 for VAAPI/QSV
	Index  int    `json:"index"`
}

// DetectGPUs lists NVIDIA cards (nvidia-smi) and render nodes (VAAPI/QSV).
func DetectGPUs(ctx context.Context) []GPUInfo {
	var out []GPUInfo
	if bin, err := exec.LookPath("nvidia-smi"); err == nil {
		cctx, cancel := context.WithTimeout(ctx, 5*time.Second)
		b, err := exec.CommandContext(cctx, bin, "--query-gpu=index,name,driver_version,memory.total", "--format=csv,noheader,nounits").Output()
		cancel()
		if err == nil {
			for _, line := range strings.Split(strings.TrimSpace(string(b)), "\n") {
				f := strings.Split(line, ", ")
				if len(f) < 4 {
					continue
				}
				idx, _ := strconv.Atoi(strings.TrimSpace(f[0]))
				mem, _ := strconv.Atoi(strings.TrimSpace(f[3]))
				out = append(out, GPUInfo{Vendor: "nvidia", Index: idx, Name: strings.TrimSpace(f[1]), Driver: strings.TrimSpace(f[2]), MemMB: mem})
			}
		}
	}
	nodes, _ := filepath.Glob("/dev/dri/renderD*")
	for i, n := range nodes {
		name := "GPU render node"
		if b, err := os.ReadFile("/sys/class/drm/" + filepath.Base(n) + "/device/vendor"); err == nil {
			switch strings.TrimSpace(string(b)) {
			case "0x8086":
				name = "Intel GPU"
			case "0x1002":
				name = "AMD GPU"
			case "0x10de":
				name = "NVIDIA GPU (render node)"
			}
		}
		out = append(out, GPUInfo{Vendor: "drm", Index: i, Name: name, Device: n})
	}
	return out
}
