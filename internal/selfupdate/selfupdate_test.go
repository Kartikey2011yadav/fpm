package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func makeTarGz(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	for name, body := range files {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(body))
	}
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func makeZip(t *testing.T, files map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, body := range files {
		w, _ := zw.Create(name)
		w.Write([]byte(body))
	}
	zw.Close()
	return buf.Bytes()
}

func TestAssetName(t *testing.T) {
	tests := []struct{ v, os, arch, want string }{
		{"0.3.0", "linux", "amd64", "fpm-0.3.0-linux-amd64.tar.gz"},
		{"0.3.0", "darwin", "arm64", "fpm-0.3.0-darwin-arm64.tar.gz"},
		{"1.0.0", "windows", "amd64", "fpm-1.0.0-windows-amd64.zip"},
	}
	for _, tt := range tests {
		if got := AssetName(tt.v, tt.os, tt.arch); got != tt.want {
			t.Errorf("AssetName(%q,%q,%q) = %q, want %q", tt.v, tt.os, tt.arch, got, tt.want)
		}
	}
}

func TestParseChecksum(t *testing.T) {
	body := "aaa  fpm-1-linux-amd64.tar.gz\nBBB  fpm-1-darwin-arm64.tar.gz\n"
	tests := []struct {
		asset, want string
		wantErr     bool
	}{
		{"fpm-1-linux-amd64.tar.gz", "aaa", false},
		{"fpm-1-darwin-arm64.tar.gz", "bbb", false},
		{"fpm-1-linux-arm64.tar.gz", "", true},
		{"linux-amd64", "", true}, // no substring matching
	}
	for _, tt := range tests {
		got, err := ParseChecksum(strings.NewReader(body), tt.asset)
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("ParseChecksum(%q) = %q, %v", tt.asset, got, err)
		}
	}
}

func TestExtractBinary(t *testing.T) {
	tests := []struct {
		name    string
		archive string
		data    []byte
		bin     string
		wantErr bool
	}{
		{"targz root", "a.tar.gz", makeTarGz(t, map[string]string{"fpm": "BIN", "LICENSE": "x"}), "fpm", false},
		{"targz nested", "a.tar.gz", makeTarGz(t, map[string]string{"dir/fpm": "BIN"}), "fpm", false},
		{"targz traversal name uses base only", "a.tar.gz", makeTarGz(t, map[string]string{"../../evil/fpm": "BIN"}), "fpm", false},
		{"targz missing", "a.tar.gz", makeTarGz(t, map[string]string{"README.md": "x"}), "fpm", true},
		{"zip", "a.zip", makeZip(t, map[string]string{"fpm.exe": "BIN", "README.md": "x"}), "fpm.exe", false},
		{"zip missing", "a.zip", makeZip(t, map[string]string{"README.md": "x"}), "fpm.exe", true},
		{"corrupt", "a.tar.gz", []byte("not gzip"), "fpm", true},
		{"unsupported", "a.rar", []byte("x"), "fpm", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			ar := filepath.Join(dir, tt.archive)
			os.WriteFile(ar, tt.data, 0o644)
			dest := filepath.Join(dir, "out", tt.bin)
			os.MkdirAll(filepath.Dir(dest), 0o755)
			err := ExtractBinary(ar, dest, tt.bin)
			if (err != nil) != tt.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tt.wantErr)
			}
			if !tt.wantErr {
				got, _ := os.ReadFile(dest)
				if string(got) != "BIN" {
					t.Errorf("content = %q", got)
				}
				// nothing escaped the destination dir
				if _, err := os.Stat(filepath.Join(dir, "..", "evil")); err == nil {
					t.Error("path traversal wrote outside dest")
				}
			}
		})
	}
}

// releaseServer serves a fake GitHub-style release for version 9.9.9.
func releaseServer(t *testing.T, goos, goarch, binContent string, corrupt bool) *httptest.Server {
	t.Helper()
	asset := AssetName("9.9.9", goos, goarch)
	var archive []byte
	if goos == "windows" {
		archive = makeZip(t, map[string]string{"fpm.exe": binContent})
	} else {
		archive = makeTarGz(t, map[string]string{"fpm": binContent})
	}
	sum := sha256.Sum256(archive)
	digest := hex.EncodeToString(sum[:])
	if corrupt {
		digest = strings.Repeat("0", 64)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/api/latest", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"tag_name":"v9.9.9"}`)
	})
	mux.HandleFunc("/dl/v9.9.9/checksums.txt", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, "%s  %s\n", digest, asset)
	})
	mux.HandleFunc("/dl/v9.9.9/"+asset, func(w http.ResponseWriter, r *http.Request) {
		w.Write(archive)
	})
	return httptest.NewServer(mux)
}

func TestLatestVersion(t *testing.T) {
	srv := releaseServer(t, "linux", "amd64", "BIN", false)
	defer srv.Close()
	v, err := LatestVersion(context.Background(), Options{APIURL: srv.URL + "/api/latest"})
	if err != nil || v != "9.9.9" {
		t.Fatalf("LatestVersion = %q, %v", v, err)
	}
	if _, err := LatestVersion(context.Background(), Options{APIURL: srv.URL + "/nope"}); err == nil {
		t.Error("expected error for 404")
	}
}

func TestUpdate(t *testing.T) {
	tests := []struct {
		name    string
		corrupt bool
		wantErr string
	}{
		{"success", false, ""},
		{"checksum mismatch leaves binary untouched", true, "integrity check failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			srv := releaseServer(t, "linux", "arm64", "NEW-BINARY", tt.corrupt)
			defer srv.Close()
			target := filepath.Join(t.TempDir(), "fpm")
			os.WriteFile(target, []byte("OLD-BINARY"), 0o755)

			err := Update(context.Background(), Options{BaseURL: srv.URL + "/dl", GOOS: "linux", GOARCH: "arm64"}, "9.9.9", target)
			got, _ := os.ReadFile(target)
			if tt.wantErr == "" {
				if err != nil || string(got) != "NEW-BINARY" {
					t.Fatalf("err=%v content=%q", err, got)
				}
				// Windows has no exec bits.
				if st, _ := os.Stat(target); runtime.GOOS != "windows" && st.Mode()&0o111 == 0 {
					t.Error("target not executable")
				}
			} else {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Fatalf("err = %v, want %q", err, tt.wantErr)
				}
				if string(got) != "OLD-BINARY" {
					t.Errorf("binary modified on failure: %q", got)
				}
			}
			// Only the binary may remain; on Windows the replaced exe is kept aside as fpm.old.
			entries, _ := os.ReadDir(filepath.Dir(target))
			for _, e := range entries {
				if e.Name() != "fpm" && !(runtime.GOOS == "windows" && e.Name() == "fpm.old") {
					t.Errorf("unexpected leftover file: %s", e.Name())
				}
			}
		})
	}
}

func TestEnvOverrides(t *testing.T) {
	t.Setenv(EnvReleaseBaseURL, "http://mirror.example/dl/")
	t.Setenv(EnvAPIURL, "http://mirror.example/api")
	o := Options{}.withDefaults()
	if o.BaseURL != "http://mirror.example/dl" || o.APIURL != "http://mirror.example/api" {
		t.Errorf("env overrides not applied: %+v", o)
	}
}
