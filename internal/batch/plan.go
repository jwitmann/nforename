// Package batch discovers configured media units and builds isolated multi-unit plans.
package batch

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"nforename/internal/cleanup"
	"nforename/internal/config"
	"nforename/internal/direct"
	"nforename/internal/fsstate"
	"nforename/internal/nfo"
	"nforename/internal/parallel"
	"nforename/internal/probe"
	"nforename/internal/render"
	"nforename/renamer"
)

// Selection chooses independent batch operation levels.
type Selection = renamer.Selection

// Planner discovers and plans configured movie/show/music-video roots without writing.
type Planner struct {
	Config *config.Config
	Cache  *probe.Cache
}

// Plan contains valid combined operations and isolated item diagnostics.
type Plan struct {
	UnitPlan    *direct.Plan
	Diagnostics []renamer.Diagnostic
}

type scanRoot struct {
	path     string
	boundary string
}

type candidate struct {
	id           int
	category     config.Category
	boundary     string
	mediaPath    string
	nfoPath      string
	titlePath    string
	seasonPath   string
	document     *nfo.Document
	documents    map[string]*nfo.Document
	association  direct.NFOAssociation
	folderName   string
	seasonName   string
	seasonNumber int64
	refresh      *probe.RefreshResult
	unitPlan     *direct.Plan
	included     bool
	inputIndex   int
}

type folderGroup struct {
	rename direct.FolderRename
	owners map[int]struct{}
}

type renameOwner struct {
	operation renamer.Operation
	owners    map[int]struct{}
	directory bool
}

// Plan discovers all selected media, isolates invalid/colliding units, and
// returns one ordered plan for unrelated valid units. An empty root scans
// configured category roots.
func (p *Planner) Plan(ctx context.Context, root string, selection Selection) (*Plan, error) {
	var roots []string
	if root != "" {
		roots = []string{root}
	}
	return p.PlanRoots(ctx, roots, selection)
}

// PlanRoots discovers all selected media below the supplied roots, isolates
// invalid/colliding units, and returns one ordered plan. Empty roots scan
// configured category roots.
func (p *Planner) PlanRoots(ctx context.Context, roots []string, selection Selection) (*Plan, error) {
	if p == nil || p.Config == nil {
		return nil, fmt.Errorf("batch planner requires configuration")
	}
	if ctx == nil {
		return nil, fmt.Errorf("batch planner requires a non-nil context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	scanRoots, diagnostics, err := p.scanRoots(roots, selection)
	if err != nil {
		return nil, err
	}
	directories := direct.NewDirectoryCache()
	candidates, discoverDiagnostics := p.discover(scanRoots, selection, directories)
	diagnostics = append(diagnostics, discoverDiagnostics...)
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	planned, phaseDiagnostics, err := p.planResolved(ctx, candidates, selection, directories)
	if err != nil {
		return nil, err
	}
	planned.Diagnostics = append(diagnostics, phaseDiagnostics...)
	return planned, nil
}

// PlanTarget resolves one NFO/media/basename target and applies the selected
// folder, season, and file operations to that single unit.
func (p *Planner) PlanTarget(ctx context.Context, input string, selection Selection) (*Plan, []renamer.Diagnostic, error) {
	if p == nil || p.Config == nil {
		return nil, nil, fmt.Errorf("target planner requires configuration")
	}
	if ctx == nil {
		return nil, nil, fmt.Errorf("target planner requires a non-nil context")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	directories := direct.NewDirectoryCache()
	target, err := direct.NewTargetResolver(p.Config, directories).Resolve(input)
	if err != nil {
		return nil, nil, err
	}
	unit := targetCandidate(target)
	planned, diagnostics, err := p.planResolved(ctx, []*candidate{unit}, selection, directories)
	if err != nil {
		return nil, nil, err
	}
	return planned, diagnostics, nil
}

// PlanTargets resolves one or more exact targets and plans them as one
// combined operation set. Per-target resolution failures are diagnostics;
// valid independent targets still enter the shared planning pipeline.
func (p *Planner) PlanTargets(ctx context.Context, inputs []string, selection Selection) (*Plan, []renamer.Diagnostic, error) {
	if p == nil || p.Config == nil {
		return nil, nil, fmt.Errorf("target planner requires configuration")
	}
	if ctx == nil {
		return nil, nil, fmt.Errorf("target planner requires a non-nil context")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	if len(inputs) == 0 {
		return nil, nil, fmt.Errorf("target planner requires at least one input")
	}
	unique := uniqueTargetInputs(inputs)
	directories := direct.NewDirectoryCache()
	candidates, resolutionDiagnostics, err := p.resolveTargets(ctx, unique, directories)
	if err != nil {
		return nil, nil, err
	}
	planned, phaseDiagnostics, err := p.planResolved(ctx, candidates, selection, directories)
	if err != nil {
		return nil, nil, err
	}
	diagnostics := mergeTargetDiagnostics(unique, candidates, resolutionDiagnostics, phaseDiagnostics)
	planned.Diagnostics = diagnostics
	return planned, diagnostics, nil
}

type targetOutcome struct {
	target direct.ResolvedTarget
	path   string
	index  int
	err    error
}

func (p *Planner) resolveTargets(ctx context.Context, unique []string, directories *direct.DirectoryCache) ([]*candidate, []renamer.Diagnostic, error) {
	outcomes := make([]targetOutcome, len(unique))
	resolver := direct.NewTargetResolver(p.Config, directories)
	workers := parallel.Workers(p.Config.Cores, len(unique))
	parallel.ForEach(len(unique), workers, func(index int) {
		if ctx.Err() != nil {
			return
		}
		target, err := resolver.Resolve(unique[index])
		outcomes[index] = targetOutcome{target: target, path: unique[index], index: index, err: err}
	})
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	var diagnostics []renamer.Diagnostic
	var candidates []*candidate
	seenPaths := make(map[string]struct{}, len(outcomes))
	seenFiles := newFileIdentityTracker()
	for _, outcome := range outcomes {
		if outcome.err != nil {
			diagnostics = append(diagnostics, renamer.Diagnostic{
				Kind: renamer.DiagnosticError, Path: outcome.path, Message: outcome.err.Error(),
			})
			continue
		}
		mediaPath := filepath.Clean(outcome.target.MediaPath)
		if _, seen := seenPaths[mediaPath]; seen {
			continue
		}
		info, err := fsstate.RegularFile(mediaPath)
		if err != nil {
			diagnostics = append(diagnostics, renamer.Diagnostic{
				Kind: renamer.DiagnosticError, Path: outcome.path, Message: err.Error(),
			})
			continue
		}
		if seenFiles.alreadySeen(info) {
			continue
		}
		seenPaths[mediaPath] = struct{}{}
		unit := targetCandidate(outcome.target)
		unit.id = len(candidates)
		unit.inputIndex = outcome.index
		candidates = append(candidates, unit)
	}
	return candidates, diagnostics, nil
}

func mergeTargetDiagnostics(unique []string, candidates []*candidate, resolution, phase []renamer.Diagnostic) []renamer.Diagnostic {
	order := make(map[string]int, len(unique)+2*len(candidates))
	for index, path := range unique {
		order[path] = index
	}
	for _, unit := range candidates {
		order[unit.mediaPath] = unit.inputIndex
		order[unit.nfoPath] = unit.inputIndex
	}
	diagnostics := append(append([]renamer.Diagnostic(nil), resolution...), phase...)
	fallback := len(unique)
	sort.SliceStable(diagnostics, func(i, j int) bool {
		return targetDiagnosticIndex(diagnostics[i].Path, order, fallback) < targetDiagnosticIndex(diagnostics[j].Path, order, fallback)
	})
	return diagnostics
}

func targetDiagnosticIndex(path string, order map[string]int, fallback int) int {
	if index, ok := order[path]; ok {
		return index
	}
	if absolute, err := fsstate.CleanAbsolute(path); err == nil {
		if index, ok := order[absolute]; ok {
			return index
		}
	}
	return fallback
}

func uniqueTargetInputs(inputs []string) []string {
	seen := make(map[string]struct{}, len(inputs))
	unique := make([]string, 0, len(inputs))
	for _, input := range inputs {
		path := input
		if input != "" {
			if absolute, err := fsstate.CleanAbsolute(input); err == nil {
				path = absolute
			}
		}
		if _, duplicate := seen[path]; duplicate {
			continue
		}
		seen[path] = struct{}{}
		unique = append(unique, path)
	}
	return unique
}

func targetCandidate(target direct.ResolvedTarget) *candidate {
	unit := &candidate{
		category:    target.Category,
		boundary:    filepath.Clean(target.MediaPath),
		mediaPath:   filepath.Clean(target.MediaPath),
		nfoPath:     target.NFOPath,
		titlePath:   target.TitlePath,
		document:    target.Document,
		documents:   target.Documents,
		association: target.Association,
		included:    true,
	}
	if target.Category.Kind.Episodic() {
		unit.seasonPath = existingSeason(target.TitlePath, filepath.Dir(target.MediaPath))
	}
	return unit
}

func (p *Planner) planResolved(ctx context.Context, candidates []*candidate, selection Selection, directories *direct.DirectoryCache) (*Plan, []renamer.Diagnostic, error) {
	var diagnostics []renamer.Diagnostic
	p.probeUnits(ctx, candidates, selection, &diagnostics)
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	candidates = p.prepareFolders(candidates, selection, &diagnostics)
	p.prepareSeasons(candidates, selection, &diagnostics)
	planningPaths := fsstate.NewCache()
	if err := p.planUnits(ctx, candidates, selection, &diagnostics, planningPaths, directories); err != nil {
		return nil, nil, err
	}
	seasonGroups, titleGroups := folderOperations(candidates, selection)
	included := make(map[int]bool, len(candidates))
	for _, unit := range candidates {
		included[unit.id] = unit.included
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, nil, err
		}
		collisions, err := collisionOwners(buildRenameOwners(candidates, seasonGroups, titleGroups, included), planningPaths)
		if err != nil {
			return nil, nil, err
		}
		if len(collisions) == 0 {
			break
		}
		for _, id := range sortedIntKeys(collisions) {
			included[id] = false
			diagnostics = append(diagnostics, renamer.Diagnostic{
				Kind: renamer.DiagnosticError, Path: candidates[id].mediaPath, Message: "cross-unit rename collision",
			})
		}
	}
	unitPlans, seasons, titles := selectedPlans(candidates, seasonGroups, titleGroups, included)
	combined, err := direct.CombinePlans(unitPlans, seasons, titles)
	if err != nil {
		return nil, nil, err
	}
	return &Plan{UnitPlan: combined, Diagnostics: diagnostics}, diagnostics, nil
}

func (p *Planner) scanRoots(inputs []string, selection Selection) ([]scanRoot, []renamer.Diagnostic, error) {
	if len(inputs) != 0 {
		roots := make([]scanRoot, 0, len(inputs))
		for _, input := range inputs {
			if input == "" {
				return nil, nil, fmt.Errorf("batch root must not be empty")
			}
			absolute, err := fsstate.CleanAbsolute(input)
			if err != nil {
				return nil, nil, err
			}
			if _, err := fsstate.Directory(absolute); err != nil {
				return nil, nil, fmt.Errorf("batch root %s: %w", absolute, err)
			}
			roots = append(roots, scanRoot{path: absolute, boundary: absolute})
		}
		if !hasActiveCategory(p.Config, selection) {
			return nil, nil, nil
		}
		return roots, nil, nil
	}
	if !hasActiveCategory(p.Config, selection) {
		return nil, nil, nil
	}
	var roots []scanRoot
	var diagnostics []renamer.Diagnostic
	for _, category := range p.Config.Categories {
		if !category.Kind.Supported() {
			continue
		}
		for _, root := range category.Roots {
			if _, err := fsstate.Directory(root); err != nil {
				diagnostics = append(diagnostics, renamer.Diagnostic{
					Kind: renamer.DiagnosticError, Path: root, Message: fmt.Sprintf("configured root %v", err),
				})
				continue
			}
			clean := filepath.Clean(root)
			roots = append(roots, scanRoot{path: clean, boundary: clean})
		}
	}
	return roots, diagnostics, nil
}

func hasActiveCategory(cfg *config.Config, selection Selection) bool {
	for _, category := range cfg.Categories {
		if category.Kind.Supported() && categoryActive(category, selection) {
			return true
		}
	}
	return false
}

func categoryActive(category config.Category, selection Selection) bool {
	return (selection.Folder && category.Templates.Folder != "") ||
		(selection.Season && category.Templates.Season != "") ||
		(selection.File && category.Templates.File != "")
}

type discovery struct {
	directories *direct.DirectoryCache
	extensions  []string
	visitedDirs map[string]struct{}
	roots       []scanRoot
	seenFiles   *fileIdentityTracker
	candidates  []*candidate
	diagnostics []renamer.Diagnostic
}

func (p *Planner) discover(roots []scanRoot, selection Selection, directories *direct.DirectoryCache) ([]*candidate, []renamer.Diagnostic) {
	scan := &discovery{
		directories: directories,
		extensions:  direct.SupportedMediaExtensions(p.Config),
		visitedDirs: make(map[string]struct{}),
		roots:       roots,
		seenFiles:   newFileIdentityTracker(),
	}
	for _, root := range roots {
		scan.walk(root.path)
	}
	return p.resolveAssociations(scan.candidates, selection, scan.diagnostics, directories)
}

func (d *discovery) walk(directory string) {
	clean := filepath.Clean(directory)
	if _, visited := d.visitedDirs[clean]; visited {
		return
	}
	d.visitedDirs[clean] = struct{}{}
	entries, err := d.directories.ReadDir(directory)
	if err != nil {
		d.diagnostics = append(d.diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: directory, Message: err.Error()})
		return
	}
	for _, entry := range entries {
		path := filepath.Join(directory, entry.Name())
		if entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		if entry.IsDir() {
			d.walk(path)
			continue
		}
		if !direct.IsMediaExtension(filepath.Ext(path), d.extensions) {
			continue
		}
		info, err := fsstate.RegularFile(path)
		if err != nil || d.seenFiles.alreadySeen(info) {
			continue
		}
		unit, diagnostic := associate(d.boundaryFor(path), path, d.directories)
		if diagnostic != nil {
			d.diagnostics = append(d.diagnostics, *diagnostic)
			continue
		}
		unit.id = len(d.candidates)
		d.candidates = append(d.candidates, unit)
	}
}

func (d *discovery) boundaryFor(mediaPath string) string {
	boundary := ""
	for _, root := range d.roots {
		if direct.PathWithin(root.path, mediaPath) && len(root.boundary) > len(boundary) {
			boundary = root.boundary
		}
	}
	return boundary
}

type fileIdentityTracker struct {
	seenIDs map[string]struct{}
	seen    []os.FileInfo
}

func newFileIdentityTracker() *fileIdentityTracker {
	return &fileIdentityTracker{seenIDs: make(map[string]struct{})}
}

func (t *fileIdentityTracker) alreadySeen(info os.FileInfo) bool {
	if identity, ok := fsstate.Identity(info); ok {
		if _, seen := t.seenIDs[identity]; seen {
			return true
		}
		t.seenIDs[identity] = struct{}{}
		return false
	}
	for _, seen := range t.seen {
		if os.SameFile(seen, info) {
			return true
		}
	}
	t.seen = append(t.seen, info)
	return false
}

func associate(boundary, mediaPath string, directories *direct.DirectoryCache) (*candidate, *renamer.Diagnostic) {
	unit := &candidate{
		boundary:  boundary,
		mediaPath: filepath.Clean(mediaPath),
		titlePath: filepath.Dir(mediaPath),
		documents: make(map[string]*nfo.Document),
		included:  true,
	}
	var err error
	unit.nfoPath, unit.association, err = movieNFO(mediaPath, directories)
	if err != nil {
		kind := renamer.DiagnosticError
		if errors.Is(err, os.ErrNotExist) {
			kind = renamer.DiagnosticSkip
			err = fmt.Errorf("required NFO is missing")
		}
		return nil, &renamer.Diagnostic{Kind: kind, Path: mediaPath, Message: err.Error()}
	}
	return unit, nil
}

type parsedDocument struct {
	document *nfo.Document
	err      error
}

func (p *Planner) resolveAssociations(candidates []*candidate, selection Selection, diagnostics []renamer.Diagnostic, directories *direct.DirectoryCache) ([]*candidate, []renamer.Diagnostic) {
	pathIndex := make(map[string]int, len(candidates))
	paths := make([]string, 0, len(candidates))
	for _, unit := range candidates {
		if _, seen := pathIndex[unit.nfoPath]; !seen {
			pathIndex[unit.nfoPath] = len(paths)
			paths = append(paths, unit.nfoPath)
		}
	}
	documents := make([]parsedDocument, len(paths))
	parallel.ForEach(len(paths), parallel.Workers(p.Config.Cores, len(paths)), func(index int) {
		document, err := nfo.ReadFile(paths[index])
		documents[index] = parsedDocument{document: document, err: err}
	})
	accepted := make([]*candidate, len(candidates))
	groups := make(map[string][]int)
	for _, unit := range candidates {
		parsed := documents[pathIndex[unit.nfoPath]]
		if parsed.err != nil {
			diagnostics = append(diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.mediaPath, Message: parsed.err.Error()})
			continue
		}
		document := parsed.document
		if unit.association != direct.NFOSidecar && document.Root().Name.Local != "movie" {
			diagnostics = append(diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.nfoPath, Message: "unexpected NFO root " + document.Root().Name.Local})
			continue
		}
		category, err := direct.CategoryForDocument(p.Config, document)
		if err != nil {
			diagnostics = append(diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.nfoPath, Message: err.Error()})
			continue
		}
		if !categoryActive(category, selection) {
			continue
		}
		if !direct.IsMediaExtension(filepath.Ext(unit.mediaPath), category.MediaExtensions) {
			continue
		}
		unit.category = category
		unit.document = document
		unit.documents[document.Root().Name.Local] = document
		accepted[unit.id] = unit
		groups[unit.nfoPath] = append(groups[unit.nfoPath], unit.id)
	}
	invalid := make(map[int]bool)
	for _, path := range sortedFallbackKeys(groups) {
		ids := groups[path]
		if len(ids) < 2 {
			continue
		}
		for _, id := range ids {
			invalid[id] = true
			diagnostics = append(diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: accepted[id].mediaPath, Message: "container NFO is shared by multiple media: " + path})
		}
	}
	valid := make([]*candidate, 0, len(candidates))
	showDocuments := direct.NewDocumentCache()
	for _, unit := range candidates {
		if accepted[unit.id] == nil || invalid[unit.id] {
			continue
		}
		if unit.category.Kind.Episodic() {
			if err := direct.ValidateSingleEpisode(unit.document); err != nil {
				diagnostics = append(diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.nfoPath, Message: "multiple episode numbering values are unsupported or ambiguous"})
				continue
			}
			showDirectory, showDocument, err := direct.FindShowDocumentWithCache(unit.boundary, filepath.Dir(unit.mediaPath), directories, showDocuments)
			if err != nil {
				kind := renamer.DiagnosticError
				if errors.Is(err, os.ErrNotExist) {
					kind = renamer.DiagnosticSkip
				}
				diagnostics = append(diagnostics, renamer.Diagnostic{Kind: kind, Path: unit.mediaPath, Message: err.Error()})
				continue
			}
			unit.titlePath = showDirectory
			unit.seasonPath = existingSeason(showDirectory, filepath.Dir(unit.mediaPath))
			unit.documents["tvshow"] = showDocument
		}
		unit.id = len(valid)
		valid = append(valid, unit)
	}
	return valid, diagnostics
}

func sortedFallbackKeys(groups map[string][]int) []string {
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func movieNFO(mediaPath string, directories *direct.DirectoryCache) (string, direct.NFOAssociation, error) {
	directory := filepath.Dir(mediaPath)
	candidates := []struct {
		name        string
		association direct.NFOAssociation
	}{
		{name: filepath.Base(direct.SameBasenameNFO(mediaPath)), association: direct.NFOSidecar},
		{name: "movie.nfo", association: direct.NFOFixed},
		{name: filepath.Base(directory) + ".nfo", association: direct.NFOFolderNamed},
	}
	for _, candidate := range candidates {
		_, exists, err := directories.Lookup(directory, candidate.name)
		if err != nil {
			return "", candidate.association, err
		}
		if exists {
			return filepath.Join(directory, candidate.name), candidate.association, nil
		}
	}
	return "", direct.NFOSidecar, os.ErrNotExist
}

func existingSeason(showRoot, mediaDirectory string) string {
	if mediaDirectory == showRoot {
		return ""
	}
	relative, err := filepath.Rel(showRoot, mediaDirectory)
	if err != nil {
		return ""
	}
	first := strings.Split(relative, string(filepath.Separator))[0]
	return filepath.Join(showRoot, first)
}

type probeOutcome struct {
	result probe.RefreshResult
	err    error
}

// probeUnits refreshes streamdetails before folder/season/file rendering, with
// configured worker concurrency. Unit planning reuses these results without
// re-probing.
func (p *Planner) probeUnits(ctx context.Context, candidates []*candidate, selection Selection, diagnostics *[]renamer.Diagnostic) {
	var indices []int
	for i, unit := range candidates {
		if !unit.included || !unitNeedsProbe(unit, selection) {
			continue
		}
		if p.Cache == nil {
			*diagnostics = append(*diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.mediaPath, Message: "batch planner requires probe cache"})
			unit.included = false
			continue
		}
		indices = append(indices, i)
	}
	if len(indices) == 0 {
		return
	}
	outcomes := make([]probeOutcome, len(candidates))
	workers := parallel.Workers(p.Config.Probe.Workers, len(indices))
	parallel.ForEach(len(indices), workers, func(position int) {
		index := indices[position]
		unit := candidates[index]
		result, err := p.Cache.Update(ctx, unit.document, unit.mediaPath, p.Config.Probe.Refresh)
		outcomes[index] = probeOutcome{result: result, err: err}
	})
	for _, index := range indices {
		unit := candidates[index]
		outcome := outcomes[index]
		if outcome.err != nil {
			*diagnostics = append(*diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.mediaPath, Message: outcome.err.Error()})
			unit.included = false
			continue
		}
		result := outcome.result
		unit.refresh = &result
	}
}

func unitNeedsProbe(unit *candidate, selection Selection) bool {
	if selection.File && unit.category.Templates.File != "" {
		return true
	}
	return folderOrSeasonNeedsProbe(unit, selection)
}

func folderOrSeasonNeedsProbe(unit *candidate, selection Selection) bool {
	folderTemplate := unit.category.Templates.Folder
	folderStreams := render.UsesStreamShortcut(folderTemplate)
	if selection.Folder && unit.titlePath != filepath.Clean(unit.boundary) && folderStreams {
		return true
	}
	if selection.Season && unit.seasonPath != "" && unit.category.Templates.Season != "" {
		if render.UsesStreamShortcut(unit.category.Templates.Season) {
			return true
		}
		if folderStreams && render.UsesFolderAlias(unit.category.Templates.Season) {
			return true
		}
	}
	return false
}

func (p *Planner) prepareFolders(candidates []*candidate, selection Selection, diagnostics *[]renamer.Diagnostic) []*candidate {
	if !selection.Folder {
		return candidates
	}
	groups := make(map[string]string)
	invalidGroups := make(map[string]bool)
	invalid := make(map[int]bool)
	reported := make(map[int]bool)
	for _, unit := range candidates {
		if !unit.included || !folderEligible(unit) {
			continue
		}
		name, err := renderFolder(unit)
		if err != nil {
			*diagnostics = append(*diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.mediaPath, Message: err.Error()})
			invalid[unit.id] = true
			reported[unit.id] = true
			continue
		}
		unit.folderName = name
		if previous, exists := groups[unit.titlePath]; exists && previous != name {
			invalidGroups[unit.titlePath] = true
			continue
		}
		groups[unit.titlePath] = name
	}
	for _, unit := range candidates {
		if !unit.included || !folderEligible(unit) {
			continue
		}
		if invalidGroups[unit.titlePath] || groups[unit.titlePath] != unit.folderName {
			invalid[unit.id] = true
		}
	}
	for _, id := range sortedBoolKeys(invalid) {
		if !reported[id] {
			*diagnostics = append(*diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: candidates[id].mediaPath, Message: "title-folder rendering is ambiguous"})
		}
	}
	for _, unit := range candidates {
		if invalid[unit.id] {
			unit.included = false
		}
	}
	return candidates
}

func folderEligible(unit *candidate) bool {
	return unit.titlePath != filepath.Clean(unit.boundary) &&
		unit.category.Kind != config.KindMusicVideo &&
		unit.category.Templates.Folder != ""
}

func renderFolder(unit *candidate) (string, error) {
	values := render.Values{Documents: unit.documents, Media: unit.document, ExistingFolder: filepath.Base(unit.titlePath)}
	return direct.RenderFolderName(unit.category, values)
}

func (p *Planner) prepareSeasons(candidates []*candidate, selection Selection, diagnostics *[]renamer.Diagnostic) {
	if !selection.Season {
		return
	}
	groups := make(map[string]string)
	seasonNumbers := make(map[string]int64)
	invalidGroups := make(map[string]bool)
	reported := make(map[int]bool)
	for _, unit := range candidates {
		if !unit.included || unit.seasonPath == "" || unit.category.Templates.Season == "" {
			continue
		}
		name, err := renderSeason(unit)
		if err != nil {
			*diagnostics = append(*diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.mediaPath, Message: err.Error()})
			reported[unit.id] = true
			invalidGroups[unit.seasonPath] = true
			continue
		}
		unit.seasonName = name
		if previous, exists := groups[unit.seasonPath]; exists && previous != name {
			invalidGroups[unit.seasonPath] = true
			continue
		}
		if number, exists := seasonNumbers[unit.seasonPath]; exists && number != unit.seasonNumber {
			invalidGroups[unit.seasonPath] = true
			continue
		}
		groups[unit.seasonPath] = name
		seasonNumbers[unit.seasonPath] = unit.seasonNumber
	}
	for _, unit := range candidates {
		if !unit.included || !invalidGroups[unit.seasonPath] {
			continue
		}
		unit.included = false
		if !reported[unit.id] {
			*diagnostics = append(*diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.mediaPath, Message: "season metadata does not agree across episode NFOs"})
		}
	}
}

func renderSeason(unit *candidate) (string, error) {
	number, err := episodeSeason(unit)
	if err != nil {
		return "", err
	}
	unit.seasonNumber = number
	values := render.Values{Documents: unit.documents, Media: unit.document, ExistingFolder: filepath.Base(unit.titlePath)}
	if render.UsesFolderAlias(unit.category.Templates.Season) {
		folderValue := unit.folderName
		if folderValue == "" && unit.category.Templates.Folder != "" {
			var err error
			folderValue, err = renderFolder(unit)
			if err != nil {
				return "", err
			}
		}
		values.FolderValue = folderValue
	}
	name, err := render.Render(unit.category.Templates.Season, unit.category.Templates.Folder, values)
	if err != nil {
		return "", err
	}
	cleaner, err := cleanup.New(unit.category.Cleanup.Season)
	if err != nil {
		return "", err
	}
	return cleaner.Clean(name)
}

func seasonName(candidates []*candidate, path string) string {
	for _, unit := range candidates {
		if unit.included && unit.seasonPath == path && unit.seasonName != "" {
			return unit.seasonName
		}
	}
	return ""
}

func episodeSeason(unit *candidate) (int64, error) {
	seasons := unit.document.Root().ChildrenNamed("season")
	if len(seasons) != 1 {
		return 0, fmt.Errorf("episode season is missing or ambiguous")
	}
	value, err := seasons[0].ScalarText()
	if err != nil {
		return 0, err
	}
	season, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("episode season is not numeric")
	}
	return season, nil
}

func (p *Planner) planUnits(ctx context.Context, candidates []*candidate, selection Selection, diagnostics *[]renamer.Diagnostic, paths *fsstate.Cache, directories *direct.DirectoryCache) error {
	type outcome struct {
		plan *direct.Plan
		err  error
	}
	outcomes := make([]outcome, len(candidates))
	workers := parallel.Workers(p.Config.Cores, len(candidates))
	parallel.ForEach(len(candidates), workers, func(index int) {
		unit := candidates[index]
		if !unit.included || ctx.Err() != nil {
			return
		}
		category := unit.category
		if !selection.File {
			category.Templates.File = ""
		}
		folderBase := ""
		folderValue := ""
		if selection.Folder && unit.folderName != "" {
			folderValue = unit.folderName
			if unit.titlePath != filepath.Clean(unit.boundary) && unit.folderName != filepath.Base(unit.titlePath) {
				folderBase = unit.folderName
			}
		}
		plan, err := (&direct.Planner{Config: p.Config, Cache: p.Cache}).PlanUnit(ctx, direct.UnitRequest{
			Category: category, MediaPath: unit.mediaPath, NFOPath: unit.nfoPath,
			TitleFolder: filepath.Base(unit.titlePath), Document: unit.document, Documents: unit.documents,
			Association: unit.association, FolderNFOBase: folderBase, FolderValue: folderValue,
			Directories: directories, Paths: paths, Refresh: unit.refresh,
		})
		outcomes[index] = outcome{plan: plan, err: err}
	})
	if err := ctx.Err(); err != nil {
		return err
	}
	for index, unit := range candidates {
		if !unit.included {
			continue
		}
		result := outcomes[index]
		if result.err != nil {
			*diagnostics = append(*diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.mediaPath, Message: result.err.Error()})
			unit.included = false
			continue
		}
		unit.unitPlan = result.plan
	}
	return nil
}

func folderOperations(candidates []*candidate, selection Selection) (seasons, titles []folderGroup) {
	seasonOwners := make(map[string]map[int]struct{})
	titleOwners := make(map[string]map[int]struct{})
	for _, unit := range candidates {
		if !unit.included {
			continue
		}
		if selection.Season && unit.seasonPath != "" && unit.category.Templates.Season != "" {
			if seasonOwners[unit.seasonPath] == nil {
				seasonOwners[unit.seasonPath] = make(map[int]struct{})
			}
			seasonOwners[unit.seasonPath][unit.id] = struct{}{}
		}
		if selection.Folder && unit.titlePath != filepath.Clean(unit.boundary) && unit.folderName != "" && unit.folderName != filepath.Base(unit.titlePath) {
			if titleOwners[unit.titlePath] == nil {
				titleOwners[unit.titlePath] = make(map[int]struct{})
			}
			titleOwners[unit.titlePath][unit.id] = struct{}{}
		}
	}
	for _, path := range sortedOwnerKeys(seasonOwners) {
		owners := seasonOwners[path]
		name := seasonName(candidates, path)
		if name != "" && name != filepath.Base(path) {
			seasons = append(seasons, folderGroup{rename: direct.FolderRename{Source: path, Target: filepath.Join(filepath.Dir(path), name)}, owners: owners})
		}
	}
	for _, path := range sortedOwnerKeys(titleOwners) {
		owners := titleOwners[path]
		name := ""
		for _, unit := range candidates {
			if unit.included && unit.titlePath == path && unit.folderName != "" {
				name = unit.folderName
				break
			}
		}
		if name == "" {
			continue
		}
		titles = append(titles, folderGroup{rename: direct.FolderRename{Source: path, Target: filepath.Join(filepath.Dir(path), name)}, owners: owners})
	}
	return seasons, titles
}

func sortedOwnerKeys(groups map[string]map[int]struct{}) []string {
	keys := make([]string, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedBoolKeys(groups map[int]bool) []int {
	keys := make([]int, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Ints(keys)
	return keys
}

func sortedIntKeys(groups map[int]struct{}) []int {
	keys := make([]int, 0, len(groups))
	for key := range groups {
		keys = append(keys, key)
	}
	sort.Ints(keys)
	return keys
}

func buildRenameOwners(candidates []*candidate, seasons, titles []folderGroup, included map[int]bool) []renameOwner {
	var operations []renameOwner
	for _, unit := range candidates {
		if !included[unit.id] || unit.unitPlan == nil {
			continue
		}
		for _, operation := range unit.unitPlan.Core.Operations {
			if operation.Kind == renamer.OperationRename {
				operations = append(operations, renameOwner{operation: operation, owners: map[int]struct{}{unit.id: {}}})
			}
		}
	}
	for _, groups := range [][]folderGroup{seasons, titles} {
		for _, group := range groups {
			owners := includedOwners(group.owners, included)
			if len(owners) != 0 {
				operations = append(operations, renameOwner{operation: renamer.Operation{Kind: renamer.OperationRename, OldPath: group.rename.Source, NewPath: group.rename.Target}, owners: owners, directory: true})
			}
		}
	}
	return operations
}

func includedOwners(owners map[int]struct{}, included map[int]bool) map[int]struct{} {
	result := make(map[int]struct{})
	for id := range owners {
		if included[id] {
			result[id] = struct{}{}
		}
	}
	return result
}

func collisionOwners(operations []renameOwner, paths *fsstate.Cache) (map[int]struct{}, error) {
	renames := make([]direct.RenamePath, 0, len(operations))
	for _, rename := range operations {
		renames = append(renames, direct.RenamePath{
			Source: rename.operation.OldPath, Target: rename.operation.NewPath, Directory: rename.directory,
		})
	}
	groups, err := direct.FindRenameCollisionsWithCache(renames, paths)
	if err != nil {
		return nil, err
	}
	collisions := make(map[int]struct{})
	for _, group := range groups {
		for _, operation := range group.Operations {
			addOwners(collisions, operations[operation].owners)
		}
	}
	return collisions, nil
}

func addOwners(destination, source map[int]struct{}) {
	for id := range source {
		destination[id] = struct{}{}
	}
}

func selectedPlans(candidates []*candidate, seasons, titles []folderGroup, included map[int]bool) ([]*direct.Plan, []direct.FolderRename, []direct.FolderRename) {
	var units []*direct.Plan
	for _, unit := range candidates {
		if included[unit.id] && unit.unitPlan != nil {
			units = append(units, unit.unitPlan)
		}
	}
	selectFolders := func(groups []folderGroup) []direct.FolderRename {
		var selected []direct.FolderRename
		for _, group := range groups {
			if len(includedOwners(group.owners, included)) != 0 {
				selected = append(selected, group.rename)
			}
		}
		return selected
	}
	return units, selectFolders(seasons), selectFolders(titles)
}
