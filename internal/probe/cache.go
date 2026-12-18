package probe

import (
	"context"
	"fmt"
	"sync"
	"time"

	"rename-tool/internal/config"
	"rename-tool/internal/nfo"
	"rename-tool/renamer"
)

// RefreshResult describes probing and the resulting in-memory or persisted NFO
// update. Pending is true only for a changed dry-run document.
type RefreshResult struct {
	Probed  bool
	Changed bool
	Pending bool
}

// NewConfiguredCache builds a Cache from configuration. A supplied prober is
// wrapped in the configured worker limiter; otherwise the configured command
// is. RefreshNever with no prober yields an empty cache that never probes.
func NewConfiguredCache(cfg *config.Config, prober renamer.Prober) (*Cache, error) {
	if cfg == nil {
		return nil, fmt.Errorf("configure probe cache: missing configuration")
	}
	if prober != nil {
		limiter, err := NewLimiter(prober, cfg.Probe.Workers)
		if err != nil {
			return nil, err
		}
		return &Cache{Prober: limiter}, nil
	}
	if cfg.Probe.Refresh == config.RefreshNever {
		return &Cache{}, nil
	}
	command, err := NewCommand(cfg.Probe.Command, time.Duration(cfg.Probe.TimeoutSeconds)*time.Second)
	if err != nil {
		return nil, err
	}
	limiter, err := NewLimiter(command, cfg.Probe.Workers)
	if err != nil {
		return nil, err
	}
	return &Cache{Prober: limiter}, nil
}

// Cache applies probe refresh policy to NFO documents. Probing runs outside
// documentMu and may be parallel; document reads, replacements, and atomic saves
// are serialized within this Cache.
type Cache struct {
	Prober renamer.Prober

	documentMu sync.Mutex
}

// Update refreshes doc according to policy. Dry-run performs the same probe and
// in-memory replacement but never saves the NFO or creates temporary files.
func (c *Cache) Update(
	ctx context.Context,
	doc *nfo.Document,
	mediaPath string,
	nfoPath string,
	policy string,
	dryRun bool,
) (RefreshResult, error) {
	var result RefreshResult
	if c == nil {
		return result, fmt.Errorf("update streamdetails: nil cache")
	}
	if doc == nil {
		return result, fmt.Errorf("update streamdetails: missing NFO document")
	}
	if mediaPath == "" {
		return result, fmt.Errorf("update streamdetails: empty media path")
	}
	switch policy {
	case config.RefreshMissing, config.RefreshAlways, config.RefreshNever:
	default:
		return result, fmt.Errorf("update streamdetails: unsupported refresh policy %q", policy)
	}
	if policy == config.RefreshNever {
		c.documentMu.Lock()
		valid := doc.Root() != nil
		c.documentMu.Unlock()
		if !valid {
			return result, fmt.Errorf("update streamdetails: missing NFO document")
		}
		return result, nil
	}

	c.documentMu.Lock()
	_, exists, err := currentStreamDetails(doc)
	c.documentMu.Unlock()
	if err != nil {
		return result, err
	}
	if policy == config.RefreshMissing && exists {
		return result, nil
	}
	if !dryRun && nfoPath == "" {
		return result, fmt.Errorf("update streamdetails: empty NFO path")
	}
	if c.Prober == nil {
		return result, fmt.Errorf("update streamdetails for %s: prober is unavailable", mediaPath)
	}
	probeResult, err := c.Prober.Probe(ctx, mediaPath)
	if err != nil {
		return result, fmt.Errorf("probe %s: %w", mediaPath, err)
	}
	result.Probed = true

	c.documentMu.Lock()
	defer c.documentMu.Unlock()
	var existing *nfo.Element
	existing, exists, err = currentStreamDetails(doc)
	if err != nil {
		return result, err
	}
	if policy == config.RefreshMissing && exists {
		return result, nil
	}
	replacement, err := StreamDetailsXML(probeResult, existing)
	if err != nil {
		return result, fmt.Errorf("map probe result for %s: %w", mediaPath, err)
	}
	if err := doc.ReplaceStreamDetails(replacement); err != nil {
		return result, fmt.Errorf("update streamdetails for %s: %w", mediaPath, err)
	}
	result.Changed = true
	if dryRun {
		result.Pending = true
		return result, nil
	}
	if err := doc.SaveAtomic(nfoPath); err != nil {
		return result, fmt.Errorf("save probed NFO for %s: %w", mediaPath, err)
	}
	return result, nil
}

func currentStreamDetails(doc *nfo.Document) (*nfo.Element, bool, error) {
	if doc == nil || doc.Root() == nil {
		return nil, false, fmt.Errorf("update streamdetails: missing NFO document")
	}
	fileinfos := doc.Root().ChildrenNamed("fileinfo")
	if len(fileinfos) > 1 {
		return nil, false, fmt.Errorf("update streamdetails: root has %d fileinfo elements", len(fileinfos))
	}
	if len(fileinfos) == 0 {
		return nil, false, nil
	}
	details := fileinfos[0].ChildrenNamed("streamdetails")
	if len(details) > 1 {
		return nil, false, fmt.Errorf("update streamdetails: fileinfo has %d streamdetails elements", len(details))
	}
	if len(details) == 0 {
		return nil, false, nil
	}
	return details[0], true, nil
}
