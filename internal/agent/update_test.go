package agent

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func agentArchive(t *testing.T, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, content := range map[string]string{"LICENSE": "MIT", "streamly-agent": body} {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(content)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		_, _ = tw.Write([]byte(content))
	}
	_ = tw.Close()
	_ = gz.Close()
	return buf.Bytes()
}

func TestReplaceBinary(t *testing.T) {
	archive := agentArchive(t, "new agent")
	sum := sha256.Sum256(archive)
	good := hex.EncodeToString(sum[:])
	checksum := good
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/o/r/releases/download/v9.9.9/checksums.txt":
			_, _ = w.Write([]byte(checksum + "  streamly-agent-linux-arm64.tar.gz\n" + good + "  other.tar.gz\n"))
		case "/o/r/releases/download/v9.9.9/streamly-agent-linux-arm64.tar.gz":
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	old := githubBase
	githubBase = srv.URL
	defer func() { githubBase = old }()

	dir := t.TempDir()
	exe := filepath.Join(dir, "streamly-agent")
	if err := os.WriteFile(exe, []byte("old agent"), 0o755); err != nil {
		t.Fatal(err)
	}

	// A tampered download is refused and the old binary stays.
	checksum = hex.EncodeToString(make([]byte, 32))
	if err := replaceBinary(context.Background(), exe, "o/r", "v9.9.9", "arm64"); err == nil {
		t.Fatal("checksum mismatch accepted")
	}
	if b, _ := os.ReadFile(exe); string(b) != "old agent" {
		t.Fatalf("binary changed after a failed update: %q", b)
	}

	checksum = good
	if err := replaceBinary(context.Background(), exe, "o/r", "v9.9.9", "arm64"); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(exe); string(b) != "new agent" {
		t.Fatalf("binary = %q", b)
	}
	if b, _ := os.ReadFile(exe + ".previous"); string(b) != "old agent" {
		t.Fatalf("previous = %q", b)
	}
	if err := replaceBinary(context.Background(), exe, "o/r", "v9.9.9", "amd64"); err == nil {
		t.Fatal("missing asset accepted")
	}
}
