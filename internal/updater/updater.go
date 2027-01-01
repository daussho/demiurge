// Package updater installs the latest verified Demiurge release.
package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	repository     = "daussho/demiurge"
	maxReleaseJSON = 2 << 20
	maxChecksums   = 1 << 20
	maxArchive     = 200 << 20
	maxBinary      = 150 << 20
)

// Updater fetches releases from GitHub. Fields are private so callers use
// New; package tests can construct a client against an httptest server.
type Updater struct {
	latestURL string
	client    *http.Client
	goos      string
	goarch    string
}

type ReleaseResult struct {
	Version string
	Updated bool
}

type release struct {
	TagName string `json:"tag_name"`
	Draft   bool   `json:"draft"`
	Assets  []struct {
		Name string `json:"name"`
		URL  string `json:"browser_download_url"`
	} `json:"assets"`
}

func New() *Updater {
	return &Updater{
		latestURL: "https://api.github.com/repos/" + repository + "/releases/latest",
		client: &http.Client{
			Timeout: 2 * time.Minute,
			CheckRedirect: func(req *http.Request, via []*http.Request) error {
				if len(via) >= 5 {
					return errors.New("too many release download redirects")
				}
				return nil
			},
		},
		goos:   runtime.GOOS,
		goarch: runtime.GOARCH,
	}
}

func (u *Updater) Update(ctx context.Context, currentVersion, executablePath string) (ReleaseResult, error) {
	if u == nil || u.client == nil || u.latestURL == "" {
		return ReleaseResult{}, errors.New("updater is not configured")
	}
	if (u.goos != "linux" && u.goos != "darwin") ||
		(u.goarch != "amd64" && u.goarch != "arm64") {
		return ReleaseResult{}, fmt.Errorf("self-update is not supported on %s/%s", u.goos, u.goarch)
	}
	latest, err := u.latestRelease(ctx)
	if err != nil {
		return ReleaseResult{}, err
	}
	version := strings.TrimPrefix(latest.TagName, "v")
	if version == "" || latest.Draft {
		return ReleaseResult{}, errors.New("latest GitHub release is invalid")
	}
	if strings.TrimPrefix(currentVersion, "v") == version {
		return ReleaseResult{Version: version}, nil
	}

	archiveName := fmt.Sprintf("demiurge_%s_%s.tar.gz", u.goos, u.goarch)
	archiveURL, ok := findAsset(latest, archiveName)
	if !ok {
		return ReleaseResult{}, fmt.Errorf("release %s has no asset for %s/%s", latest.TagName, u.goos, u.goarch)
	}
	checksumsURL, ok := findAsset(latest, "checksums.txt")
	if !ok {
		return ReleaseResult{}, errors.New("latest release has no checksums.txt")
	}
	checksums, err := u.get(ctx, checksumsURL, maxChecksums)
	if err != nil {
		return ReleaseResult{}, fmt.Errorf("download release checksums: %w", err)
	}
	expected, ok := checksumFor(string(checksums), archiveName)
	if !ok {
		return ReleaseResult{}, errors.New("release checksums do not include the platform archive")
	}
	archive, err := u.get(ctx, archiveURL, maxArchive)
	if err != nil {
		return ReleaseResult{}, fmt.Errorf("download release archive: %w", err)
	}
	sum := sha256.Sum256(archive)
	if !strings.EqualFold(hex.EncodeToString(sum[:]), expected) {
		return ReleaseResult{}, errors.New("release archive checksum mismatch")
	}
	binary, err := extractBinary(archive)
	if err != nil {
		return ReleaseResult{}, err
	}
	if err := replaceExecutable(executablePath, binary); err != nil {
		return ReleaseResult{}, err
	}
	return ReleaseResult{Version: version, Updated: true}, nil
}

func (u *Updater) latestRelease(ctx context.Context) (release, error) {
	raw, err := u.get(ctx, u.latestURL, maxReleaseJSON)
	if err != nil {
		return release{}, fmt.Errorf("query latest GitHub release: %w", err)
	}
	var result release
	if err := json.Unmarshal(raw, &result); err != nil {
		return release{}, errors.New("invalid latest GitHub release response")
	}
	return result, nil
}

func (u *Updater) get(ctx context.Context, address string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, errors.New("invalid release URL")
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "demiurge-updater")
	resp, err := u.client.Do(req)
	if err != nil {
		return nil, errors.New("release request failed")
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("release server returned HTTP %d", resp.StatusCode)
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || int64(len(raw)) > limit {
		return nil, errors.New("release response exceeds size limit")
	}
	return raw, nil
}

func findAsset(latest release, name string) (string, bool) {
	for _, asset := range latest.Assets {
		if asset.Name == name && asset.URL != "" {
			return asset.URL, true
		}
	}
	return "", false
}

func checksumFor(contents, name string) (string, bool) {
	for _, line := range strings.Split(contents, "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && (fields[1] == name || fields[1] == "*"+name) && len(fields[0]) == sha256.Size*2 {
			if _, err := hex.DecodeString(fields[0]); err == nil {
				return fields[0], true
			}
		}
	}
	return "", false
}

func extractBinary(archive []byte) ([]byte, error) {
	reader, err := gzip.NewReader(bytes.NewReader(archive))
	if err != nil {
		return nil, errors.New("invalid release archive")
	}
	defer func() { _ = reader.Close() }()
	tarReader := tar.NewReader(reader)
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return nil, errors.New("invalid release archive")
		}
		if header.Name != "demiurge" || header.Typeflag != tar.TypeReg {
			continue
		}
		if header.Size < 1 || header.Size > maxBinary {
			return nil, errors.New("release binary has invalid size")
		}
		binary, err := io.ReadAll(io.LimitReader(tarReader, maxBinary+1))
		if err != nil || int64(len(binary)) != header.Size {
			return nil, errors.New("could not read release binary")
		}
		return binary, nil
	}
	return nil, errors.New("release archive does not contain demiurge")
}

func replaceExecutable(path string, binary []byte) (err error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return fmt.Errorf("resolve installed binary: %w", err)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		return fmt.Errorf("stat installed binary: %w", err)
	}
	dir := filepath.Dir(resolved)
	temp, err := os.CreateTemp(dir, ".demiurge-update-*")
	if err != nil {
		return fmt.Errorf("create temporary update in install directory: %w", err)
	}
	tempName := temp.Name()
	defer func() {
		_ = os.Remove(tempName)
	}()
	if err := temp.Chmod(info.Mode().Perm()); err != nil {
		_ = temp.Close()
		return fmt.Errorf("set updated binary permissions: %w", err)
	}
	if _, err := temp.Write(binary); err != nil {
		_ = temp.Close()
		return fmt.Errorf("write updated binary: %w", err)
	}
	if err := temp.Sync(); err != nil {
		_ = temp.Close()
		return fmt.Errorf("sync updated binary: %w", err)
	}
	if err := temp.Close(); err != nil {
		return fmt.Errorf("close updated binary: %w", err)
	}
	if err := os.Rename(tempName, resolved); err != nil {
		return fmt.Errorf("replace installed binary (check write permissions): %w", err)
	}
	return nil
}
