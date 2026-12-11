package services

import (
	"encoding/json"
	"strings"
	"sync"
	"time"

	"streamly/app/facades"
	"streamly/app/models"
	"streamly/internal/ffmpeg"
)

// GPU acceleration for broadcasts (Settings → Hardware). With it on, CPU
// profiles (x264/x265) encode on the server's GPU and the source can be
// decoded there too; only encoders and decoders that passed a trial on that
// server are used. If a broadcast fails because of the GPU (a driver error,
// NVENC session limit…), its next attempts run on the CPU for a while.

type HardwareSettings struct {
	// Encoder: off | auto | nvenc | qsv | vaapi | amf
	Encoder string `json:"encoder"`
	// Decoder: off | auto | cuda | qsv | vaapi
	Decoder     string `json:"decoder"`
	NvencGPU    int    `json:"nvenc_gpu"`    // which NVIDIA card (0 = first)
	VAAPIDevice string `json:"vaapi_device"` // render node for VAAPI/QSV
}

func defaultHardware() HardwareSettings {
	return HardwareSettings{Encoder: "auto", Decoder: "auto", VAAPIDevice: ffmpeg.DefaultVAAPIDevice}
}

func GetHardware() HardwareSettings {
	h := defaultHardware()
	loadSetting("hardware", &h)
	return h
}

func validateHardware(h HardwareSettings) error {
	switch h.Encoder {
	case "off", "auto", "nvenc", "qsv", "vaapi", "amf":
	default:
		return fieldError("encoder", "Choose off, automatic, NVIDIA NVENC, Intel Quick Sync, VAAPI or AMD AMF.")
	}
	switch h.Decoder {
	case "off", "auto", "cuda", "qsv", "vaapi":
	default:
		return fieldError("decoder", "Choose off, automatic, CUDA, Quick Sync or VAAPI.")
	}
	if h.NvencGPU < 0 || h.NvencGPU > 15 {
		return fieldError("nvenc_gpu", "Choose a GPU number between 0 and 15.")
	}
	if h.VAAPIDevice != "" && (!strings.HasPrefix(h.VAAPIDevice, "/dev/dri/renderD") || strings.ContainsAny(h.VAAPIDevice, " ,:;'\"")) {
		return fieldError("vaapi_device", "Use a render node such as /dev/dri/renderD128.")
	}
	return nil
}

// capsFor is what the server running a broadcast verified it can do.
func capsFor(serverID string, local *ffmpeg.Capabilities) *ffmpeg.Capabilities {
	if serverID == "" {
		return local
	}
	var srv models.StreamingServer
	if facades.Orm().Query().Where("id", serverID).First(&srv) != nil || srv.ID == "" || srv.Kind == "local" {
		return local
	}
	b, _ := json.Marshal(srv.Capabilities)
	var c ffmpeg.Capabilities
	if json.Unmarshal(b, &c) != nil {
		return nil
	}
	return &c
}

type hwPlan struct {
	encoder string // nvenc, qsv, vaapi, amf or ""
	decoder string // cuda, qsv, vaapi or ""
	gpu     int
	device  string
}

func (h hwPlan) used() bool { return h.encoder != "" || h.decoder != "" }

// planHardware decides what a broadcast's run uses on its server.
func planHardware(caps *ffmpeg.Capabilities) hwPlan {
	set := GetHardware()
	p := hwPlan{encoder: ffmpeg.PickAccelerator(set.Encoder, caps), gpu: set.NvencGPU, device: set.VAAPIDevice}
	if caps == nil {
		return hwPlan{}
	}
	verified := func(d string) bool {
		for _, x := range caps.HWDecoders {
			if x == d {
				return true
			}
		}
		return false
	}
	switch set.Decoder {
	case "off":
	case "auto":
		if d := ffmpeg.DecoderFor(p.encoder); d != "" && verified(d) {
			p.decoder = d
		} else {
			for _, d := range []string{"cuda", "qsv", "vaapi"} {
				if verified(d) {
					p.decoder = d
					break
				}
			}
		}
	default:
		if verified(set.Decoder) {
			p.decoder = set.Decoder
		}
	}
	return p
}

// ---- falling back to the CPU

var gpuState = struct {
	mu   sync.Mutex
	runs map[string]bool      // run id → used the GPU
	off  map[string]time.Time // broadcast id → CPU only until
}{runs: map[string]bool{}, off: map[string]time.Time{}}

// GPUFallbackFor is how long a broadcast stays on the CPU after a GPU error.
var GPUFallbackFor = 30 * time.Minute

func gpuAllowed(broadcastID string) bool {
	gpuState.mu.Lock()
	defer gpuState.mu.Unlock()
	until, ok := gpuState.off[broadcastID]
	return !ok || time.Now().After(until)
}

func rememberGPURun(runID string, used bool) {
	gpuState.mu.Lock()
	defer gpuState.mu.Unlock()
	if used {
		gpuState.runs[runID] = true
	} else {
		delete(gpuState.runs, runID)
	}
}

var gpuErrorHints = []string{"nvenc", "cuda", "openencodesession", "no capable devices", "vaapi", "va_", "vaerror", "qsv", "mfx",
	"hwaccel", "hwupload", "hwdevice", "device creation failed", "encoding entrypoint", "amf", "libva", "nvidia", "driver does not support"}

// gpuFailure reports whether a run that used the GPU failed because of it;
// the broadcast then runs on the CPU for GPUFallbackFor.
func gpuFailure(runID, broadcastID, errMsg string) bool {
	gpuState.mu.Lock()
	used := gpuState.runs[runID]
	delete(gpuState.runs, runID)
	gpuState.mu.Unlock()
	if !used {
		return false
	}
	m := strings.ToLower(errMsg)
	for _, h := range gpuErrorHints {
		if strings.Contains(m, h) {
			gpuState.mu.Lock()
			gpuState.off[broadcastID] = time.Now().Add(GPUFallbackFor)
			gpuState.mu.Unlock()
			return true
		}
	}
	return false
}
