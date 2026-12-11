package services

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestGPUFailureFallsBackToTheCPU(t *testing.T) {
	assert.True(t, gpuAllowed("b1"))

	// A CPU run's error never blames the GPU.
	rememberGPURun("r0", false)
	assert.False(t, gpuFailure("r0", "b1", "OpenEncodeSessionEx failed: out of memory"))

	// A GPU run that failed for another reason keeps the GPU.
	rememberGPURun("r1", true)
	assert.False(t, gpuFailure("r1", "b1", "Server returned 404 Not Found"))
	assert.True(t, gpuAllowed("b1"))

	// A GPU error moves the broadcast to the CPU.
	rememberGPURun("r2", true)
	assert.True(t, gpuFailure("r2", "b1", "[h264_nvenc] OpenEncodeSessionEx failed: incompatible client key (21)"))
	assert.False(t, gpuAllowed("b1"))
	assert.True(t, gpuAllowed("b2"), "other broadcasts keep the GPU")
}
