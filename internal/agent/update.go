package agent

import (
	"archive/tar"
	"bufio"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"streamly/internal/buildinfo"
	"streamly/internal/node"
)

// Updating from the panel: the agent downloads the release the panel runs
// (streamly-agent-linux-<arch>.tar.gz from GitHub), checks it against the
// release's checksums.txt, replaces its own binary and exits; systemd
// starts the new one (Restart=always, as install.sh --agent sets up).

var (
	versionRe = regexp.MustCompile(`^v\d+\.\d+\.\d+([-.][0-9A-Za-z.-]+)?$`)
	repoRe    = regexp.MustCompile(`^[A-Za-z0-9_.-]+/[A-Za-z0-9_.-]+$`)
	// githubBase is where releases are downloaded from (tests point it elsewhere).
	githubBase = "https://github.com"
	// exitAfterUpdate ends the process so systemd restarts the new binary.
	exitAfterUpdate = func() { time.Sleep(time.Second); os.Exit(0) }
)

func (a *Agent) update(ctx context.Context, req node.AgentUpdate) error {
	if !versionRe.MatchString(req.Version) || !repoRe.MatchString(req.Repo) {
		return errors.New("invalid version or repository")
	}
	if req.Version == buildinfo.Version {
		return fmt.Errorf("already on %s", req.Version)
	}
	if n := len(a.engine.Active()); n > 0 {
		return fmt.Errorf("%d broadcast(s) are running here; stop them first", n)
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if exe, err = filepath.EvalSymlinks(exe); err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	if err := replaceBinary(ctx, exe, req.Repo, req.Version, runtime.GOARCH); err != nil {
		return err
	}
	a.logger.Info("agent updated; restarting", "version", req.Version)
	go exitAfterUpdate()
	return nil
}

// replaceBinary installs streamly-agent from a release over exe.
func replaceBinary(ctx context.Context, exe, repo, version, arch string) error {
	asset := "streamly-agent-linux-" + arch + ".tar.gz"
	base := githubBase + "/" + repo + "/releases/download/" + version + "/"
	sums, err := fetch(ctx, base+"checksums.txt", 1<<20)
	if err != nil {
		return fmt.Errorf("checksums: %w", err)
	}
	want := ""
	sc := bufio.NewScanner(strings.NewReader(string(sums)))
	for sc.Scan() {
		if f := strings.Fields(sc.Text()); len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			want = f[0]
		}
	}
	if want == "" {
		return fmt.Errorf("the release has no checksum for %s", asset)
	}
	archive, err := fetch(ctx, base+asset, 256<<20)
	if err != nil {
		return fmt.Errorf("download: %w", err)
	}
	if sum := sha256.Sum256(archive); hex.EncodeToString(sum[:]) != want {
		return errors.New("checksum mismatch: the download is corrupt or was tampered with")
	}
	gz, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return err
	}
	tr := tar.NewReader(gz)
	for {
		h, err := tr.Next()
		if err == io.EOF {
			return errors.New("the archive has no streamly-agent")
		}
		if err != nil {
			return err
		}
		if filepath.Base(h.Name) != "streamly-agent" || h.Typeflag != tar.TypeReg {
			continue
		}
		tmp := exe + ".new"
		f, err := os.OpenFile(tmp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
		if err != nil {
			return fmt.Errorf("can't write next to %s (%w); update with: sudo bash install.sh --agent --upgrade", exe, err)
		}
		_, cerr := io.Copy(f, io.LimitReader(tr, 512<<20))
		if err := f.Close(); cerr == nil {
			cerr = err
		}
		if cerr != nil {
			_ = os.Remove(tmp)
			return cerr
		}
		_ = os.Rename(exe, exe+".previous")
		if err := os.Rename(tmp, exe); err != nil {
			_ = os.Rename(exe+".previous", exe)
			return err
		}
		return nil
	}
}

func fetch(ctx context.Context, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "streamly-agent/"+buildinfo.Version)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: HTTP %d", url, res.StatusCode)
	}
	return io.ReadAll(io.LimitReader(res.Body, limit))
}
