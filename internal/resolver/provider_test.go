package resolver

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Kartikey2011yadav/fpm/internal/client"
	"github.com/Kartikey2011yadav/fpm/internal/config"
)

// indexServer serves a PEP 691 index. Files with a ".metadata" companion are
// listed with core-metadata=true; wheel bodies are only served when `wheels` has them.
type indexServer struct {
	srv          *httptest.Server
	metadataHits atomic.Int32
	wheelHits    atomic.Int32
	files        map[string][]map[string]any
	metadata     map[string]string // filename -> METADATA text
	wheels       map[string][]byte
}

func newIndexServer(t *testing.T) *indexServer {
	t.Helper()
	is := &indexServer{files: map[string][]map[string]any{}, metadata: map[string]string{}, wheels: map[string][]byte{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/simple/", func(w http.ResponseWriter, r *http.Request) {
		name := strings.Trim(strings.TrimPrefix(r.URL.Path, "/simple/"), "/")
		w.Header().Set("Content-Type", "application/vnd.pypi.simple.v1+json")
		json.NewEncoder(w).Encode(map[string]any{"name": name, "files": is.files[name]})
	})
	mux.HandleFunc("/files/", func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/files/")
		if fn, ok := strings.CutSuffix(p, ".metadata"); ok {
			is.metadataHits.Add(1)
			if m, ok := is.metadata[fn]; ok {
				w.Write([]byte(m))
				return
			}
			http.NotFound(w, r)
			return
		}
		is.wheelHits.Add(1)
		if b, ok := is.wheels[p]; ok {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	})
	is.srv = httptest.NewServer(mux)
	t.Cleanup(is.srv.Close)
	return is
}

func (is *indexServer) addFile(project, filename string, extra map[string]any) {
	f := map[string]any{"filename": filename, "url": is.srv.URL + "/files/" + filename, "hashes": map[string]string{"sha256": "00"}}
	for k, v := range extra {
		f[k] = v
	}
	is.files[project] = append(is.files[project], f)
}

// addWheel publishes a wheel body with its real SHA-256 (the client verifies downloads).
func (is *indexServer) addWheel(project, filename string, body []byte, extra map[string]any) {
	is.wheels[filename] = body
	sum := sha256.Sum256(body)
	is.addFile(project, filename, extra)
	f := is.files[project][len(is.files[project])-1]
	f["hashes"] = map[string]string{"sha256": hex.EncodeToString(sum[:])}
}

func (is *indexServer) provider(t *testing.T, pythonFull string) *registryProvider {
	t.Helper()
	c := client.New(client.ClientOptions{
		Indexes:     []config.IndexConfig{{Name: "t", URL: is.srv.URL + "/simple", Default: true}},
		CacheDir:    t.TempDir(),
		Concurrency: 4,
	})
	return newRegistryProvider(c, platformTags(), pythonFull)
}

func TestProviderUsesStandaloneMetadataWithoutDownloadingWheel(t *testing.T) {
	is := newIndexServer(t)
	is.addFile("x", "x-1.0-py3-none-any.whl", map[string]any{"core-metadata": true})
	is.metadata["x-1.0-py3-none-any.whl"] = "Metadata-Version: 2.1\nName: x\nVersion: 1.0\nRequires-Dist: y>=1\nRequires-Dist: z; extra == \"fast\"\n"
	p := is.provider(t, "3.11.0")

	cands, err := p.Candidates(context.Background(), name("x"))
	if err != nil || len(cands) != 1 {
		t.Fatalf("cands=%v err=%v", cands, err)
	}
	deps, err := p.Dependencies(context.Background(), name("x"), cands[0])
	if err != nil {
		t.Fatal(err)
	}
	if len(deps) != 2 || deps[0].Name.Normalized() != "y" {
		t.Errorf("deps = %v", deps)
	}
	if is.wheelHits.Load() != 0 {
		t.Errorf("wheel was downloaded %d time(s); PEP 658 metadata should be enough", is.wheelHits.Load())
	}
	// cached: asking again must not hit the network
	p.Dependencies(context.Background(), name("x"), cands[0])
	if is.metadataHits.Load() != 1 {
		t.Errorf("metadata fetched %d times, want 1", is.metadataHits.Load())
	}
}

func TestProviderFallsBackToWheelWhenNoMetadata(t *testing.T) {
	is := newIndexServer(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("old-1.0.dist-info/METADATA")
	fmt.Fprint(w, "Metadata-Version: 2.1\nName: old\nVersion: 1.0\nRequires-Dist: dep\n")
	zw.Close()
	is.addWheel("old", "old-1.0-py3-none-any.whl", buf.Bytes(), nil) // no core-metadata advertised
	p := is.provider(t, "3.11.0")

	cands, _ := p.Candidates(context.Background(), name("old"))
	deps, err := p.Dependencies(context.Background(), name("old"), cands[0])
	if err != nil || len(deps) != 1 || deps[0].Name.Normalized() != "dep" {
		t.Fatalf("deps=%v err=%v", deps, err)
	}
	if is.metadataHits.Load() != 0 || is.wheelHits.Load() != 1 {
		t.Errorf("metadata=%d wheel=%d, want 0/1", is.metadataHits.Load(), is.wheelHits.Load())
	}
}

func TestProviderFallsBackWhenAdvertisedMetadataIsMissing(t *testing.T) {
	is := newIndexServer(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, _ := zw.Create("m-1.0.dist-info/METADATA")
	fmt.Fprint(w, "Metadata-Version: 2.1\nName: m\nVersion: 1.0\nRequires-Dist: viawheel\n")
	zw.Close()
	is.addWheel("m", "m-1.0-py3-none-any.whl", buf.Bytes(), map[string]any{"dist-info-metadata": true}) // advertised but 404
	p := is.provider(t, "3.11.0")
	cands, _ := p.Candidates(context.Background(), name("m"))
	deps, err := p.Dependencies(context.Background(), name("m"), cands[0])
	if err != nil || len(deps) != 1 || deps[0].Name.Normalized() != "viawheel" {
		t.Fatalf("deps=%v err=%v", deps, err)
	}
}

func TestProviderRequiresPython(t *testing.T) {
	tests := []struct {
		name, python string
		requires     string
		want         int
	}{
		{"allowed", "3.11.0", ">=3.8", 1},
		{"too new", "3.11.0", ">=3.13", 0},
		{"too old", "3.12.0", "&lt;3.12", 0}, // HTML-escaped as served by PyPI
		{"escaped but allowed", "3.11.0", "&gt;=3.8", 1},
		{"unparseable never excludes", "3.11.0", "garbage??", 1},
		{"empty", "3.11.0", "", 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			is := newIndexServer(t)
			is.addFile("p", "p-1.0-py3-none-any.whl", map[string]any{"requires-python": tt.requires})
			cands, err := is.provider(t, tt.python).Candidates(context.Background(), name("p"))
			if err != nil || len(cands) != tt.want {
				t.Errorf("got %d candidates (err %v), want %d", len(cands), err, tt.want)
			}
		})
	}
}
