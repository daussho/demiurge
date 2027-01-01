package updater

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestUpdateVerifiesAndAtomicallyReplacesBinary(t *testing.T) {
	newBinary := []byte("new demiurge binary")
	archive := testArchive(t, newBinary)
	sum := sha256.Sum256(archive)
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/latest":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v20270101.0.2",
				"assets": []map[string]string{
					{"name": "demiurge_linux_amd64.tar.gz", "browser_download_url": server.URL + "/archive"},
					{"name": "checksums.txt", "browser_download_url": server.URL + "/checksums"},
				},
			})
		case "/checksums":
			_, _ = fmt.Fprintf(w, "%s  demiurge_linux_amd64.tar.gz\n", hex.EncodeToString(sum[:]))
		case "/archive":
			_, _ = w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	executable := filepath.Join(dir, "demiurge")
	if err := os.WriteFile(executable, []byte("old binary"), 0755); err != nil {
		t.Fatal(err)
	}
	updater := New()
	updater.latestURL = server.URL + "/latest"
	updater.client = server.Client()
	updater.goos, updater.goarch = "linux", "amd64"
	result, err := updater.Update(context.Background(), "20270101.0.1", executable)
	if err != nil || !result.Updated || result.Version != "20270101.0.2" {
		t.Fatalf("result=%+v err=%v", result, err)
	}
	got, err := os.ReadFile(executable)
	if err != nil || !bytes.Equal(got, newBinary) {
		t.Fatalf("updated binary=%q err=%v", got, err)
	}
	info, err := os.Stat(executable)
	if err != nil || info.Mode().Perm() != 0755 {
		t.Fatalf("updated mode=%v err=%v", info.Mode(), err)
	}
}

func TestUpdateNoopAndRejectsBadChecksum(t *testing.T) {
	archive := testArchive(t, []byte("binary"))
	var server *httptest.Server
	server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			_ = json.NewEncoder(w).Encode(map[string]any{
				"tag_name": "v20270101.0.2",
				"assets": []map[string]string{
					{"name": "demiurge_linux_amd64.tar.gz", "browser_download_url": server.URL + "/archive"},
					{"name": "checksums.txt", "browser_download_url": server.URL + "/checksums"},
				},
			})
			return
		}
		if r.URL.Path == "/checksums" {
			_, _ = fmt.Fprintln(w, "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa  demiurge_linux_amd64.tar.gz")
			return
		}
		_, _ = w.Write(archive)
	}))
	defer server.Close()
	updater := New()
	updater.latestURL = server.URL + "/latest"
	updater.client = server.Client()
	updater.goos, updater.goarch = "linux", "amd64"
	if result, err := updater.Update(context.Background(), "20270101.0.2", "unused"); err != nil || result.Updated {
		t.Fatalf("same version result=%+v err=%v", result, err)
	}
	target := filepath.Join(t.TempDir(), "demiurge")
	if err := os.WriteFile(target, []byte("old"), 0755); err != nil {
		t.Fatal(err)
	}
	if _, err := updater.Update(context.Background(), "20270101.0.1", target); err == nil {
		t.Fatal("checksum mismatch accepted")
	}
	got, err := os.ReadFile(target)
	if err != nil || string(got) != "old" {
		t.Fatalf("binary changed after failed verification: %q err=%v", got, err)
	}
}

func TestChecksumAndArchiveValidation(t *testing.T) {
	if _, ok := checksumFor("bad  demiurge_linux_amd64.tar.gz\n", "demiurge_linux_amd64.tar.gz"); ok {
		t.Fatal("invalid checksum accepted")
	}
	if _, err := extractBinary([]byte("not an archive")); err == nil {
		t.Fatal("invalid archive accepted")
	}
	if _, err := extractBinary(testArchive(t, []byte("other file"))); err == nil {
		t.Fatal("archive without executable accepted")
	}
}

func testArchive(t *testing.T, binary []byte) []byte {
	t.Helper()
	var data bytes.Buffer
	gzipWriter := gzip.NewWriter(&data)
	tarWriter := tar.NewWriter(gzipWriter)
	if string(binary) == "other file" {
		if err := tarWriter.WriteHeader(&tar.Header{Name: "other", Mode: 0755, Size: int64(len(binary)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tarWriter.Write(binary); err != nil {
			t.Fatal(err)
		}
	} else {
		if err := tarWriter.WriteHeader(&tar.Header{Name: "demiurge", Mode: 0755, Size: int64(len(binary)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := tarWriter.Write(binary); err != nil {
			t.Fatal(err)
		}
	}
	if err := tarWriter.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gzipWriter.Close(); err != nil {
		t.Fatal(err)
	}
	return data.Bytes()
}
