package direct

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rename-tool/internal/cleanup"
	"rename-tool/internal/config"
	"rename-tool/internal/fsstate"
	"rename-tool/internal/nfo"
	"rename-tool/internal/probe"
	"rename-tool/internal/render"
	"rename-tool/renamer"
)

// Planner constructs complete direct-file plans without writing any files.
type Planner struct {
	Config *config.Config
	Cache  *probe.Cache
}

type nfoUpdate struct {
	path      string
	document  *nfo.Document
	operation int
}

// Plan combines the public operation list with private NFO and rename state.
type Plan struct {
	Core    renamer.Plan
	updates []nfoUpdate
	renames *renamePlan
}

type mediaUnit struct {
	category          config.Category
	mediaPath         string
	nfoPath           string
	titleFolder       string
	companionSuffixes []string
	document          *nfo.Document
	values            render.Values
}

// Plan resolves one exact direct input, performs any required read-only probe,
// and returns a validated plan. NFO updates are initially in memory only.
func (p *Planner) Plan(ctx context.Context, input string) (*Plan, error) {
	if p == nil || p.Config == nil {
		return nil, fmt.Errorf("direct planner requires configuration")
	}
	unit, err := p.resolveUnit(input)
	if err != nil {
		return nil, err
	}
	if unit.category.Templates.File == "" {
		return emptyPlan()
	}
	if p.Cache == nil {
		return nil, fmt.Errorf("direct planner requires probe cache")
	}
	refresh, err := p.Cache.Update(ctx, unit.document, unit.mediaPath, unit.nfoPath, p.Config.Probe.Refresh, true)
	if err != nil {
		return nil, fmt.Errorf("plan direct media %s: %w", unit.mediaPath, err)
	}
	rendered, err := render.Render(unit.category.Templates.File, unit.category.Templates.Folder, unit.values)
	if err != nil {
		return nil, fmt.Errorf("render direct filename for %s: %w", unit.mediaPath, err)
	}
	cleaner, err := cleanup.New(unit.category.Cleanup.File)
	if err != nil {
		return nil, fmt.Errorf("configure direct file cleanup: %w", err)
	}
	newStem, err := cleaner.Clean(rendered)
	if err != nil {
		return nil, fmt.Errorf("clean direct filename for %s: %w", unit.mediaPath, err)
	}
	return assemblePlan(unit, newStem, refresh)
}

func emptyPlan() (*Plan, error) {
	renames, err := planRenames(nil)
	if err != nil {
		return nil, err
	}
	return &Plan{renames: renames}, nil
}

func (p *Planner) resolveUnit(input string) (*mediaUnit, error) {
	category, root, err := selectCategory(p.Config, input)
	if err != nil {
		return nil, err
	}
	mediaPath, nfoPath, err := resolveInput(input, p.Config.MediaExtensions)
	if err != nil {
		return nil, err
	}
	document, err := nfo.ReadFile(nfoPath)
	if err != nil {
		return nil, err
	}
	unit := &mediaUnit{
		category:          category,
		mediaPath:         mediaPath,
		nfoPath:           nfoPath,
		companionSuffixes: append([]string(nil), p.Config.CompanionSuffixes...),
		document:          document,
		values: render.Values{
			Documents: make(map[string]*nfo.Document),
			Media:     document,
		},
	}
	switch category.Kind {
	case config.KindMovie:
		if document.Root().Name.Local != "movie" {
			return nil, fmt.Errorf("direct movie NFO %s has root %q", nfoPath, document.Root().Name.Local)
		}
		unit.titleFolder = filepath.Base(filepath.Dir(mediaPath))
		unit.values.Documents["movie"] = document
	case config.KindShow:
		if document.Root().Name.Local != "episodedetails" {
			return nil, fmt.Errorf("direct episode NFO %s has root %q", nfoPath, document.Root().Name.Local)
		}
		if err := validateSingleEpisode(document); err != nil {
			return nil, fmt.Errorf("episode NFO %s: %w", nfoPath, err)
		}
		showRoot, showDocument, err := findShowDocument(root, filepath.Dir(mediaPath))
		if err != nil {
			return nil, err
		}
		unit.titleFolder = filepath.Base(showRoot)
		unit.values.Documents["tvshow"] = showDocument
		unit.values.Documents["episodedetails"] = document
	default:
		return nil, fmt.Errorf("direct kind %q is reserved for a later phase", category.Kind)
	}
	unit.values.ExistingFolder = unit.titleFolder
	return unit, nil
}

func selectCategory(cfg *config.Config, input string) (config.Category, string, error) {
	absolute, err := filepath.Abs(input)
	if err != nil {
		return config.Category{}, "", err
	}
	absolute = filepath.Clean(absolute)
	bestLength := -1
	var matches []config.Category
	var bestRoot string
	for _, category := range cfg.Categories {
		for _, root := range category.Roots {
			root = filepath.Clean(root)
			if !pathWithin(root, absolute) {
				continue
			}
			if len(root) > bestLength {
				bestLength = len(root)
				matches = []config.Category{category}
				bestRoot = root
			} else if len(root) == bestLength {
				matches = append(matches, category)
			}
		}
	}
	if len(matches) == 0 {
		return config.Category{}, "", fmt.Errorf("direct input %s is outside configured category roots", absolute)
	}
	if len(matches) != 1 {
		return config.Category{}, "", fmt.Errorf("direct input %s has ambiguous category roots", absolute)
	}
	return matches[0], bestRoot, nil
}

func pathWithin(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func validateSingleEpisode(document *nfo.Document) error {
	for _, name := range []string{"season", "episode"} {
		if len(document.Root().ChildrenNamed(name)) > 1 {
			return fmt.Errorf("multiple %s values are unsupported or ambiguous", name)
		}
	}
	return nil
}

func findShowDocument(root, mediaDirectory string) (string, *nfo.Document, error) {
	for current := filepath.Clean(mediaDirectory); pathWithin(root, current); current = filepath.Dir(current) {
		candidate := filepath.Join(current, "tvshow.nfo")
		if _, err := fsstate.RegularFile(candidate); err == nil {
			document, err := nfo.ReadFile(candidate)
			if err != nil {
				return "", nil, err
			}
			if document.Root().Name.Local != "tvshow" {
				return "", nil, fmt.Errorf("show NFO %s has root %q", candidate, document.Root().Name.Local)
			}
			return current, document, nil
		} else if !os.IsNotExist(err) {
			return "", nil, fmt.Errorf("inspect show NFO %s: %w", candidate, err)
		}
		if current == filepath.Clean(root) {
			break
		}
	}
	return "", nil, fmt.Errorf("episode requires tvshow.nfo between %s and %s", mediaDirectory, root)
}

func assemblePlan(unit *mediaUnit, newStem string, refresh probe.RefreshResult) (*Plan, error) {
	plan := &Plan{}
	if refresh.Changed {
		operation := len(plan.Core.Operations)
		plan.Core.Operations = append(plan.Core.Operations, renamer.Operation{
			Kind: renamer.OperationNFOUpdate, OldPath: unit.nfoPath, NewPath: unit.nfoPath,
		})
		plan.updates = append(plan.updates, nfoUpdate{path: unit.nfoPath, document: unit.document, operation: operation})
	}
	var renames []fileRename
	addRename := func(source, target string) {
		if filepath.Clean(source) == filepath.Clean(target) {
			return
		}
		operation := len(plan.Core.Operations)
		plan.Core.Operations = append(plan.Core.Operations, renamer.Operation{
			Kind: renamer.OperationRename, OldPath: source, NewPath: target,
		})
		renames = append(renames, fileRename{source: source, target: target, operation: operation})
	}
	mediaExtension := filepath.Ext(unit.mediaPath)
	oldStem := strings.TrimSuffix(filepath.Base(unit.mediaPath), mediaExtension)
	mediaTarget := filepath.Join(filepath.Dir(unit.mediaPath), newStem+mediaExtension)
	addRename(unit.mediaPath, mediaTarget)
	nfoTarget := filepath.Join(filepath.Dir(unit.nfoPath), newStem+".nfo")
	addRename(unit.nfoPath, nfoTarget)
	companions, err := discoverCompanions(unit.mediaPath, unit.nfoPath, oldStem, newStem, unit.companionSuffixes)
	if err != nil {
		return nil, err
	}
	for _, companion := range companions {
		addRename(companion.source, companion.target)
	}
	renameState, err := planRenames(renames)
	if err != nil {
		return nil, fmt.Errorf("plan direct renames for %s: %w", unit.mediaPath, err)
	}
	plan.renames = renameState
	return plan, nil
}

func discoverCompanions(mediaPath, nfoPath, oldStem, newStem string, suffixes []string) ([]fileRename, error) {
	directory := filepath.Dir(mediaPath)
	entries, err := os.ReadDir(directory)
	if err != nil {
		return nil, fmt.Errorf("scan companions in %s: %w", directory, err)
	}
	var renames []fileRename
	for _, entry := range entries {
		candidate := filepath.Join(directory, entry.Name())
		if candidate == mediaPath || candidate == nfoPath {
			continue
		}
		if _, err := fsstate.RegularFile(candidate); err != nil {
			continue
		}
		targetName, matched := companionName(entry.Name(), oldStem, newStem, suffixes)
		if matched {
			renames = append(renames, fileRename{source: candidate, target: filepath.Join(directory, targetName)})
		}
	}
	return renames, nil
}

func companionName(name, oldStem, newStem string, suffixes []string) (string, bool) {
	bestLength := -1
	bestName := ""
	for _, suffix := range suffixes {
		middle, matched := companionMiddle(name, oldStem, suffix)
		if !matched || len(suffix) <= bestLength {
			continue
		}
		bestLength = len(suffix)
		bestName = newStem + middle + suffix
	}
	return bestName, bestLength >= 0
}

func companionMiddle(name, oldStem, suffix string) (string, bool) {
	if !strings.HasPrefix(name, oldStem) || !strings.HasSuffix(name, suffix) {
		return "", false
	}
	if len(name) < len(oldStem)+len(suffix) {
		return "", false
	}
	middle := name[len(oldStem) : len(name)-len(suffix)]
	if middle == "" {
		return "", true
	}
	if !strings.HasPrefix(suffix, ".") || !strings.HasPrefix(middle, ".") || len(middle) < 2 || strings.Contains(middle[1:], ".") {
		return "", false
	}
	return middle, true
}

// Apply performs validated NFO updates first, then collision-safe file renames.
func (p *Plan) Apply() (renamer.ApplyResult, error) {
	var result renamer.ApplyResult
	if p == nil || p.renames == nil {
		return result, fmt.Errorf("apply direct plan: uninitialized plan")
	}
	if err := p.renames.validateSources(); err != nil {
		return result, err
	}
	for _, update := range p.updates {
		if err := update.document.SaveAtomic(update.path); err != nil {
			return result, fmt.Errorf("apply NFO update %s: %w", update.path, err)
		}
		if _, renamed := p.renames.sources[update.path]; renamed {
			if err := p.renames.refreshSource(update.path); err != nil {
				return result, fmt.Errorf("refresh updated NFO %s: %w", update.path, err)
			}
		}
		result.Completed = append(result.Completed, p.Core.Operations[update.operation])
	}
	if err := p.renames.apply(func(operation int) {
		result.Completed = append(result.Completed, p.Core.Operations[operation])
	}); err != nil {
		return result, err
	}
	return result, nil
}
