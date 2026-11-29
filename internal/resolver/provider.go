package resolver

import (
	"bytes"
	"context"
	"fmt"
	"html"
	"os"
	"path/filepath"
	"sync"

	"github.com/Kartikey2011yadav/fpm/internal/client"
	"github.com/Kartikey2011yadav/fpm/internal/pep440"
	"github.com/Kartikey2011yadav/fpm/internal/pep508"
	"github.com/Kartikey2011yadav/fpm/internal/platform"
	"github.com/Kartikey2011yadav/fpm/internal/wheel"
	"github.com/Kartikey2011yadav/fpm/pkg/types"
)

// Candidate is one installable version of a package.
type Candidate struct {
	Version pep440.Version
	URL     string
	Hash    string
	// Meta is provider-private data (the registry provider keeps the file here).
	Meta any
}

// Provider supplies package versions and their dependencies. The registry
// implementation talks to PyPI; tests use an in-memory index.
type Provider interface {
	// Candidates returns every installable version of name (any order).
	Candidates(ctx context.Context, name types.PackageName) ([]Candidate, error)
	// Dependencies returns the raw Requires-Dist of a candidate, markers intact.
	Dependencies(ctx context.Context, name types.PackageName, c Candidate) ([]pep508.Requirement, error)
}

// registryProvider resolves against a PyPI-style index via client.RegistryClient.
type registryProvider struct {
	client     *client.RegistryClient
	tagSet     *platform.TagSet
	pythonFull string // e.g. "3.11.0", for Requires-Python filtering

	mu   sync.Mutex
	deps map[string][]pep508.Requirement
}

func newRegistryProvider(c *client.RegistryClient, tagSet *platform.TagSet, pythonFull string) *registryProvider {
	return &registryProvider{client: c, tagSet: tagSet, pythonFull: pythonFull, deps: map[string][]pep508.Requirement{}}
}

func (p *registryProvider) Candidates(ctx context.Context, name types.PackageName) ([]Candidate, error) {
	detail, err := p.client.FetchPackageVersions(ctx, name)
	if err != nil {
		return nil, err
	}
	type scored struct {
		c        Candidate
		priority int
		pure     bool
	}
	best := map[string]scored{}
	for _, f := range detail.Files {
		if f.IsYanked() {
			continue
		}
		whl, err := wheel.ParseFilename(f.Filename)
		if err != nil {
			continue
		}
		if !p.pythonAllowed(f.RequiresPython) {
			continue
		}
		ok, priority := p.tagSet.Compatible(whl.Tags())
		if !ok {
			continue
		}
		s := scored{Candidate{Version: whl.Version, URL: f.URL, Hash: f.SHA256(), Meta: f}, priority, whl.IsPureWheel()}
		key := whl.Version.String()
		if cur, exists := best[key]; !exists || (s.pure && !cur.pure) || (s.pure == cur.pure && s.priority < cur.priority) {
			best[key] = s
		}
	}
	out := make([]Candidate, 0, len(best))
	for _, s := range best {
		out = append(out, s.c)
	}
	return out, nil
}

func (p *registryProvider) Dependencies(ctx context.Context, name types.PackageName, c Candidate) ([]pep508.Requirement, error) {
	key := name.Normalized() + "==" + c.Version.String()
	p.mu.Lock()
	if d, ok := p.deps[key]; ok {
		p.mu.Unlock()
		return d, nil
	}
	p.mu.Unlock()

	file, ok := c.Meta.(client.SimpleFile)
	if !ok || file.URL == "" {
		return nil, nil
	}
	// Prefer the standalone metadata file (PEP 658): a few KB instead of the whole wheel.
	if file.HasCoreMetadata() {
		if raw, ferr := p.client.FetchMetadata(ctx, file); ferr == nil {
			if meta, perr := wheel.ParseMetadata(bytes.NewReader(raw)); perr == nil {
				deps := parseRequiresDist(meta.RequiresDist)
				p.mu.Lock()
				p.deps[key] = deps
				p.mu.Unlock()
				return deps, nil
			}
		}
	}
	tmpDir, err := os.MkdirTemp("", "fpm-metadata-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmpDir)
	wheelPath := filepath.Join(tmpDir, file.Filename)
	if err := p.client.DownloadWheel(ctx, file, wheelPath); err != nil {
		return nil, fmt.Errorf("downloading %s for metadata: %w", file.Filename, err)
	}
	meta, err := wheel.ReadMetadataFromZip(wheelPath)
	if err != nil {
		return nil, fmt.Errorf("reading metadata of %s: %w", file.Filename, err)
	}
	deps := parseRequiresDist(meta.RequiresDist)
	p.mu.Lock()
	p.deps[key] = deps
	p.mu.Unlock()
	return deps, nil
}

func parseRequiresDist(lines []string) []pep508.Requirement {
	var deps []pep508.Requirement
	for _, s := range lines {
		if r, err := pep508.ParseRequirement(s); err == nil {
			deps = append(deps, r)
		}
	}
	return deps
}

// pythonAllowed applies a file's Requires-Python to the target interpreter.
// Unparseable or empty specifiers never exclude a file.
func (p *registryProvider) pythonAllowed(requiresPython string) bool {
	if requiresPython == "" || p.pythonFull == "" {
		return true
	}
	specs, err := pep440.ParseSpecifiers(html.UnescapeString(requiresPython))
	if err != nil {
		return true
	}
	v, err := pep440.Parse(p.pythonFull)
	if err != nil {
		return true
	}
	return specs.Contains(v)
}
