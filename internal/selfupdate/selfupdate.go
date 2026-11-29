// Package selfupdate downloads, verifies and installs fpm release archives.
package selfupdate

import (
	"archive/tar"
	"archive/zip"
	"bufio"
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
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	DefaultRepo        = "Kartikey2011yadav/fpm"
	EnvReleaseBaseURL  = "FPM_RELEASE_BASE_URL"
	EnvAPIURL          = "FPM_API_URL"
	maxBinarySize      = 512 << 20
	defaultHTTPTimeout = 5 * time.Minute
)

// Options configures an update. Zero values select GitHub and the running platform.
type Options struct {
	// BaseURL holds release assets as <BaseURL>/v<version>/<asset>.
	BaseURL string
	// APIURL returns JSON with a "tag_name" field for the latest release.
	APIURL string
	GOOS   string
	GOARCH string
	Client *http.Client
}

func (o Options) withDefaults() Options {
	if o.BaseURL == "" {
		o.BaseURL = os.Getenv(EnvReleaseBaseURL)
	}
	if o.BaseURL == "" {
		o.BaseURL = "https://github.com/" + DefaultRepo + "/releases/download"
	}
	if o.APIURL == "" {
		o.APIURL = os.Getenv(EnvAPIURL)
	}
	if o.APIURL == "" {
		o.APIURL = "https://api.github.com/repos/" + DefaultRepo + "/releases/latest"
	}
	if o.GOOS == "" {
		o.GOOS = runtime.GOOS
	}
	if o.GOARCH == "" {
		o.GOARCH = runtime.GOARCH
	}
	if o.Client == nil {
		o.Client = &http.Client{Timeout: defaultHTTPTimeout}
	}
	o.BaseURL = strings.TrimRight(o.BaseURL, "/")
	return o
}

// AssetName returns the release archive name for a version (without a leading "v").
func AssetName(version, goos, goarch string) string {
	ext := ".tar.gz"
	if goos == "windows" {
		ext = ".zip"
	}
	return fmt.Sprintf("fpm-%s-%s-%s%s", version, goos, goarch, ext)
}

// BinaryName returns the executable name inside the archive.
func BinaryName(goos string) string {
	if goos == "windows" {
		return "fpm.exe"
	}
	return "fpm"
}

// LatestVersion returns the latest release version without a leading "v".
func LatestVersion(ctx context.Context, opts Options) (string, error) {
	opts = opts.withDefaults()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, opts.APIURL, nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "fpm-self-update")
	resp, err := opts.Client.Do(req)
	if err != nil {
		return "", fmt.Errorf("checking latest release: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("checking latest release: HTTP %d from %s", resp.StatusCode, opts.APIURL)
	}
	var rel struct {
		TagName string `json:"tag_name"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&rel); err != nil {
		return "", fmt.Errorf("parsing release info: %w", err)
	}
	v := strings.TrimPrefix(rel.TagName, "v")
	if v == "" {
		return "", errors.New("no releases found")
	}
	return v, nil
}

// ParseChecksum finds the hex digest for asset in a checksums.txt body.
func ParseChecksum(body io.Reader, asset string) (string, error) {
	sc := bufio.NewScanner(body)
	for sc.Scan() {
		f := strings.Fields(sc.Text())
		if len(f) == 2 && strings.TrimPrefix(f[1], "*") == asset {
			return strings.ToLower(f[0]), nil
		}
	}
	if err := sc.Err(); err != nil {
		return "", err
	}
	return "", fmt.Errorf("no checksum listed for %s", asset)
}

// Fetch downloads version's archive for the platform into dir, verifies its
// SHA256 against checksums.txt, and returns the archive path.
func Fetch(ctx context.Context, opts Options, version, dir string) (string, error) {
	opts = opts.withDefaults()
	asset := AssetName(version, opts.GOOS, opts.GOARCH)
	base := fmt.Sprintf("%s/v%s", opts.BaseURL, version)

	sumResp, err := get(ctx, opts.Client, base+"/checksums.txt")
	if err != nil {
		return "", fmt.Errorf("downloading checksums: %w", err)
	}
	want, err := ParseChecksum(sumResp, asset)
	sumResp.Close()
	if err != nil {
		return "", err
	}

	body, err := get(ctx, opts.Client, base+"/"+asset)
	if err != nil {
		return "", fmt.Errorf("downloading %s: %w", asset, err)
	}
	defer body.Close()

	out := filepath.Join(dir, asset)
	f, err := os.Create(out)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	_, err = io.Copy(io.MultiWriter(f, h), body)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		os.Remove(out)
		return "", fmt.Errorf("downloading %s: %w", asset, err)
	}
	if got := hex.EncodeToString(h.Sum(nil)); got != want {
		os.Remove(out)
		return "", fmt.Errorf("integrity check failed for %s: expected sha256:%s, got sha256:%s", asset, want, got)
	}
	return out, nil
}

func get(ctx context.Context, c *http.Client, url string) (io.ReadCloser, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "fpm-self-update")
	resp, err := c.Do(req)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		resp.Body.Close()
		return nil, fmt.Errorf("HTTP %d from %s", resp.StatusCode, url)
	}
	return resp.Body, nil
}

// ExtractBinary writes the fpm executable found in archive (.tar.gz or .zip)
// to dest with mode 0755. Only the entry's base name is used, never its path.
func ExtractBinary(archive, dest, binaryName string) error {
	var err error
	switch {
	case strings.HasSuffix(archive, ".zip"):
		err = extractZip(archive, dest, binaryName)
	case strings.HasSuffix(archive, ".tar.gz"), strings.HasSuffix(archive, ".tgz"):
		err = extractTarGz(archive, dest, binaryName)
	default:
		err = fmt.Errorf("unsupported archive type: %s", archive)
	}
	return err
}

func writeBinary(dest string, r io.Reader) error {
	f, err := os.OpenFile(dest, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o755)
	if err != nil {
		return err
	}
	n, err := io.Copy(f, io.LimitReader(r, maxBinarySize+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err == nil && n > maxBinarySize {
		err = errors.New("binary in archive is unreasonably large")
	}
	if err != nil {
		os.Remove(dest)
		return err
	}
	return os.Chmod(dest, 0o755)
}

func extractTarGz(archive, dest, binaryName string) error {
	f, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("reading %s: %w", archive, err)
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("%s not found in %s", binaryName, filepath.Base(archive))
		}
		if err != nil {
			return fmt.Errorf("reading %s: %w", archive, err)
		}
		if hdr.Typeflag == tar.TypeReg && path.Base(hdr.Name) == binaryName {
			return writeBinary(dest, tr)
		}
	}
}

func extractZip(archive, dest, binaryName string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return fmt.Errorf("reading %s: %w", archive, err)
	}
	defer zr.Close()
	for _, zf := range zr.File {
		if zf.FileInfo().IsDir() || path.Base(zf.Name) != binaryName {
			continue
		}
		rc, err := zf.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		return writeBinary(dest, rc)
	}
	return fmt.Errorf("%s not found in %s", binaryName, filepath.Base(archive))
}

// Replace atomically swaps newBin into target. newBin must be on the same
// filesystem. On Windows the running executable cannot be overwritten, but it
// can be renamed, so the old file is moved aside first.
func Replace(newBin, target string) error {
	if runtime.GOOS == "windows" {
		old := target + ".old"
		_ = os.Remove(old)
		if err := os.Rename(target, old); err != nil {
			return err
		}
		if err := os.Rename(newBin, target); err != nil {
			_ = os.Rename(old, target)
			return err
		}
		return nil
	}
	return os.Rename(newBin, target)
}

// Update installs version over the executable at target. Returns when done.
func Update(ctx context.Context, opts Options, version, target string) error {
	opts = opts.withDefaults()
	dir := filepath.Dir(target)
	work, err := os.MkdirTemp(dir, ".fpm-update-")
	if err != nil {
		return fmt.Errorf("cannot write to %s: %w (try with sudo)", dir, err)
	}
	defer os.RemoveAll(work)

	archive, err := Fetch(ctx, opts, version, work)
	if err != nil {
		return err
	}
	staged := filepath.Join(work, BinaryName(opts.GOOS))
	if err := ExtractBinary(archive, staged, BinaryName(opts.GOOS)); err != nil {
		return err
	}
	if err := Replace(staged, target); err != nil {
		return fmt.Errorf("failed to replace %s: %w (try with sudo)", target, err)
	}
	return nil
}
