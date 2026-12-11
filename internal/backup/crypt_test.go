package backup

import (
	"bytes"
	"crypto/rand"
	"io"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func seal(t *testing.T, plain []byte, pass string) []byte {
	t.Helper()
	var out bytes.Buffer
	w, err := NewWriter(&out, pass)
	require.NoError(t, err)
	_, err = w.Write(plain)
	require.NoError(t, err)
	require.NoError(t, w.Close())
	return out.Bytes()
}

func TestRoundTripSizes(t *testing.T) {
	for _, n := range []int{0, 1, chunkSize - 1, chunkSize, chunkSize + 1, 3*chunkSize + 77} {
		plain := make([]byte, n)
		_, _ = rand.Read(plain)
		r, err := NewReader(bytes.NewReader(seal(t, plain, "correct horse")), "correct horse")
		require.NoError(t, err, n)
		got, err := io.ReadAll(r)
		require.NoError(t, err, n)
		assert.True(t, bytes.Equal(plain, got), "size %d", n)
	}
}

func TestRejectsWrongPassTamperingAndTruncation(t *testing.T) {
	plain := make([]byte, 2*chunkSize+10)
	_, _ = rand.Read(plain)
	file := seal(t, plain, "secret one")

	_, err := NewReader(bytes.NewReader(file), "secret two")
	assert.ErrorIs(t, err, ErrWrongPassword)

	_, err = NewReader(bytes.NewReader([]byte("not a backup at all, really")), "x")
	assert.ErrorIs(t, err, ErrNotBackup)

	bad := append([]byte{}, file...)
	bad[len(bad)/2] ^= 1
	r, err := NewReader(bytes.NewReader(bad), "secret one")
	if err == nil {
		_, err = io.ReadAll(r)
	}
	assert.ErrorIs(t, err, ErrWrongPassword)

	// Cut at a chunk boundary: the final-chunk flag is missing.
	cut := file[:headerLen+4+chunkSize+16]
	r, err = NewReader(bytes.NewReader(cut), "secret one")
	require.NoError(t, err)
	_, err = io.ReadAll(r)
	assert.ErrorIs(t, err, ErrTruncated)
}
