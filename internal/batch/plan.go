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

	"rename-tool/internal/cleanup"
	"rename-tool/internal/config"
	"rename-tool/internal/direct"
	"rename-tool/internal/fsstate"
	"rename-tool/internal/nfo"
	"rename-tool/internal/probe"
	"rename-tool/internal/render"
	"rename-tool/renamer"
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
	category     config.Category
	path         string
	categoryRoot string
}

type candidate struct {
	id           int
	category     config.Category
	categoryRoot string
	mediaPath    string
	nfoPath      string
	titlePath    string
	showRoot     string
	seasonPath   string
	document     *nfo.Document
	showDocument *nfo.Document
	documents    map[string]*nfo.Document
	association  direct.NFOAssociation
	folderName   string
	seasonName   string
	seasonNumber int64
	refresh      *probe.RefreshResult
	unitPlan     *direct.Plan
	included     bool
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
// returns one ordered plan for unrelated valid units.
func (p *Planner) Plan(ctx context.Context, root string, selection Selection) (*Plan, error) {
	if p == nil || p.Config == nil {
		return nil, fmt.Errorf("batch planner requires configuration")
	}
	roots, diagnostics, err := p.scanRoots(root, selection)
	if err != nil {
		return nil, err
	}
	candidates, discoverDiagnostics := p.discover(roots)
	diagnostics = append(diagnostics, discoverDiagnostics...)
	p.probeUnits(ctx, candidates, selection, &diagnostics)
	candidates = p.prepareFolders(candidates, selection, &diagnostics)
	p.prepareSeasons(candidates, selection, &diagnostics)
	p.planUnits(ctx, candidates, selection, &diagnostics)
	seasonGroups, titleGroups := folderOperations(candidates, selection)
	included := make(map[int]bool, len(candidates))
	for _, unit := range candidates {
		included[unit.id] = unit.included
	}
	for {
		collisions, err := collisionOwners(buildRenameOwners(candidates, seasonGroups, titleGroups, included))
		if err != nil {
			return nil, err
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
		return nil, err
	}
	return &Plan{UnitPlan: combined, Diagnostics: diagnostics}, nil
}

func (p *Planner) scanRoots(input string, selection Selection) ([]scanRoot, []renamer.Diagnostic, error) {
	if input != "" {
		absolute, err := filepath.Abs(input)
		if err != nil {
			return nil, nil, err
		}
		absolute = filepath.Clean(absolute)
		category, root, err := direct.SelectCategory(p.Config, absolute)
		if err != nil {
			return nil, nil, err
		}
		if !supportedKind(category.Kind) {
			return nil, nil, nil
		}
		if _, err := fsstate.Directory(absolute); err != nil {
			return nil, nil, fmt.Errorf("batch root %s: %w", absolute, err)
		}
		if categoryActive(category, selection) {
			return []scanRoot{{category: category, path: absolute, categoryRoot: root}}, nil, nil
		}
		return nil, nil, nil
	}
	var roots []scanRoot
	var diagnostics []renamer.Diagnostic
	for _, category := range p.Config.Categories {
		if !categoryActive(category, selection) || !supportedKind(category.Kind) {
			continue
		}
		for _, root := range category.Roots {
			if _, err := fsstate.Directory(root); err != nil {
				diagnostics = append(diagnostics, renamer.Diagnostic{
					Kind: renamer.DiagnosticError, Path: root, Message: fmt.Sprintf("configured root %v", err),
				})
				continue
			}
			roots = append(roots, scanRoot{category: category, path: filepath.Clean(root), categoryRoot: filepath.Clean(root)})
		}
	}
	return roots, diagnostics, nil
}

func supportedKind(kind config.Kind) bool {
	return kind == config.KindMovie || kind == config.KindShow || kind == config.KindMusicVideo
}

func categoryActive(category config.Category, selection Selection) bool {
	return (selection.Folder && category.Templates.Folder != "") ||
		(selection.Season && category.Templates.Season != "") ||
		(selection.File && category.Templates.File != "")
}

func (p *Planner) discover(roots []scanRoot) ([]*candidate, []renamer.Diagnostic) {
	var candidates []*candidate
	var diagnostics []renamer.Diagnostic
	var seen []os.FileInfo
	showCache := make(map[string]*nfo.Document)
	for _, root := range roots {
		_ = filepath.WalkDir(root.path, func(path string, entry os.DirEntry, walkErr error) error {
			if walkErr != nil {
				diagnostics = append(diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: path, Message: walkErr.Error()})
				return nil
			}
			if entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
				return nil
			}
			associationRoot := root
			category, categoryRoot, err := direct.SelectCategory(p.Config, path)
			if err != nil {
				diagnostics = append(diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: path, Message: err.Error()})
				return nil
			}
			if !supportedKind(category.Kind) {
				return nil
			}
			if !direct.IsMediaExtension(filepath.Ext(path), category.MediaExtensions) {
				return nil
			}
			info, err := fsstate.RegularFile(path)
			if err != nil || previouslySeen(seen, info) {
				return nil
			}
			seen = append(seen, info)
			associationRoot.category = category
			associationRoot.categoryRoot = categoryRoot
			unit, diagnostic := p.associate(associationRoot, path, showCache)
			if diagnostic != nil {
				diagnostics = append(diagnostics, *diagnostic)
				return nil
			}
			unit.id = len(candidates)
			candidates = append(candidates, unit)
			return nil
		})
	}
	return resolveAssociations(candidates, diagnostics)
}

func previouslySeen(seen []os.FileInfo, current os.FileInfo) bool {
	for _, info := range seen {
		if os.SameFile(info, current) {
			return true
		}
	}
	return false
}

func (p *Planner) associate(root scanRoot, mediaPath string, showCache map[string]*nfo.Document) (*candidate, *renamer.Diagnostic) {
	unit := &candidate{
		category: root.category, categoryRoot: root.categoryRoot, mediaPath: filepath.Clean(mediaPath), included: true,
	}
	var err error
	switch root.category.Kind {
	case config.KindMovie:
		unit.nfoPath, unit.association, err = movieNFO(mediaPath)
		unit.titlePath = filepath.Dir(mediaPath)
	case config.KindMusicVideo:
		unit.nfoPath = direct.SameBasenameNFO(mediaPath)
		unit.titlePath = filepath.Dir(mediaPath)
	case config.KindShow:
		unit.nfoPath = direct.SameBasenameNFO(mediaPath)
		unit.showRoot, unit.titlePath, err = showRoot(root.categoryRoot, filepath.Dir(mediaPath), showCache)
		if err == nil {
			unit.showDocument = showCache[filepath.Join(unit.showRoot, "tvshow.nfo")]
			unit.seasonPath = existingSeason(unit.showRoot, filepath.Dir(mediaPath))
		}
	default:
		err = fmt.Errorf("kind %s is out of scope", root.category.Kind)
	}
	if err != nil {
		kind := renamer.DiagnosticError
		if errors.Is(err, os.ErrNotExist) {
			kind = renamer.DiagnosticSkip
		}
		return nil, &renamer.Diagnostic{Kind: kind, Path: mediaPath, Message: err.Error()}
	}
	if _, err := fsstate.RegularFile(unit.nfoPath); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, &renamer.Diagnostic{Kind: renamer.DiagnosticSkip, Path: mediaPath, Message: "required NFO is missing"}
		}
		return nil, &renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.nfoPath, Message: err.Error()}
	}
	unit.documents = make(map[string]*nfo.Document)
	return unit, nil
}

func resolveAssociations(candidates []*candidate, diagnostics []renamer.Diagnostic) ([]*candidate, []renamer.Diagnostic) {
	fallbacks := make(map[string][]int)
	for _, unit := range candidates {
		fallbacks[unit.nfoPath] = append(fallbacks[unit.nfoPath], unit.id)
	}
	invalid := make(map[int]bool)
	for _, path := range sortedFallbackKeys(fallbacks) {
		ids := fallbacks[path]
		if len(ids) < 2 {
			continue
		}
		for _, id := range ids {
			invalid[id] = true
			diagnostics = append(diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: candidates[id].mediaPath, Message: "container NFO is shared by multiple media: " + path})
		}
	}
	valid := make([]*candidate, 0, len(candidates))
	for _, unit := range candidates {
		if invalid[unit.id] {
			continue
		}
		document, err := nfo.ReadFile(unit.nfoPath)
		if err != nil {
			diagnostics = append(diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.mediaPath, Message: err.Error()})
			continue
		}
		if !validRoot(unit, document) {
			diagnostics = append(diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.nfoPath, Message: "unexpected NFO root " + document.Root().Name.Local})
			continue
		}
		unit.document = document
		unit.documents[document.Root().Name.Local] = document
		if unit.category.Kind == config.KindShow {
			if err := direct.ValidateSingleEpisode(document); err != nil {
				diagnostics = append(diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.nfoPath, Message: "multiple episode numbering values are unsupported or ambiguous"})
				continue
			}
			showDocument := unit.showDocument
			if showDocument == nil {
				showDocument, err = nfo.ReadFile(filepath.Join(unit.showRoot, "tvshow.nfo"))
				if err != nil {
					diagnostics = append(diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.mediaPath, Message: err.Error()})
					continue
				}
			}
			if showDocument.Root().Name.Local != "tvshow" {
				diagnostics = append(diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.mediaPath, Message: "unexpected tvshow.nfo root"})
				continue
			}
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

func validRoot(unit *candidate, document *nfo.Document) bool {
	return (unit.category.Kind == config.KindMovie && document.Root().Name.Local == "movie") ||
		(unit.category.Kind == config.KindMusicVideo && document.Root().Name.Local == "musicvideo") ||
		(unit.category.Kind == config.KindShow && document.Root().Name.Local == "episodedetails")
}

func movieNFO(mediaPath string) (string, direct.NFOAssociation, error) {
	sidecar := direct.SameBasenameNFO(mediaPath)
	found, err := nfoCandidate(sidecar)
	if err != nil {
		return "", direct.NFOSidecar, err
	}
	if found {
		return sidecar, direct.NFOSidecar, nil
	}
	container := filepath.Join(filepath.Dir(mediaPath), "movie.nfo")
	found, err = nfoCandidate(container)
	if err != nil {
		return "", direct.NFOFixed, err
	}
	if found {
		return container, direct.NFOFixed, nil
	}
	folderNamed := filepath.Join(filepath.Dir(mediaPath), filepath.Base(filepath.Dir(mediaPath))+".nfo")
	found, err = nfoCandidate(folderNamed)
	if err != nil {
		return "", direct.NFOFolderNamed, err
	}
	if found {
		return folderNamed, direct.NFOFolderNamed, nil
	}
	return "", direct.NFOSidecar, os.ErrNotExist
}

// nfoCandidate distinguishes a genuinely absent candidate from an existing but
// invalid one (symlink, directory, permission), which must be an error.
func nfoCandidate(path string) (bool, error) {
	if _, err := fsstate.RegularFile(path); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	return true, nil
}

func showRoot(root, mediaDirectory string, cache map[string]*nfo.Document) (string, string, error) {
	showRoot, document, err := direct.FindShowDocument(root, mediaDirectory)
	if err != nil {
		return "", "", err
	}
	cache[filepath.Join(showRoot, "tvshow.nfo")] = document
	return showRoot, showRoot, nil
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

// probeUnits refreshes streamdetails before folder/season rendering when those
// selected templates read stream shortcuts, so batch names use the same probed
// values as direct mode. Unit planning reuses these results without re-probing.
func (p *Planner) probeUnits(ctx context.Context, candidates []*candidate, selection Selection, diagnostics *[]renamer.Diagnostic) {
	for _, unit := range candidates {
		if !unit.included || !folderOrSeasonNeedsProbe(unit, selection) {
			continue
		}
		if p.Cache == nil {
			*diagnostics = append(*diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.mediaPath, Message: "batch planner requires probe cache"})
			unit.included = false
			continue
		}
		result, err := p.Cache.Update(ctx, unit.document, unit.mediaPath, p.Config.Probe.Refresh)
		if err != nil {
			*diagnostics = append(*diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.mediaPath, Message: err.Error()})
			unit.included = false
			continue
		}
		unit.refresh = &result
	}
}

func folderOrSeasonNeedsProbe(unit *candidate, selection Selection) bool {
	folderTemplate := unit.category.Templates.Folder
	folderStreams := render.UsesStreamShortcut(folderTemplate)
	if selection.Folder && unit.titlePath != filepath.Clean(unit.categoryRoot) && folderStreams {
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
		if unit.titlePath == filepath.Clean(unit.categoryRoot) || unit.category.Kind == config.KindMusicVideo || unit.category.Templates.Folder == "" {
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

func renderFolder(unit *candidate) (string, error) {
	values := render.Values{Documents: unit.documents, Media: unit.document, ExistingFolder: filepath.Base(unit.titlePath)}
	rendered, err := render.RenderFolder(unit.category.Templates.Folder, values)
	if err != nil {
		return "", err
	}
	cleaner, err := cleanup.New(unit.category.Cleanup.Folder)
	if err != nil {
		return "", err
	}
	return cleaner.Clean(rendered)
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
		if !invalidGroups[unit.seasonPath] {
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

func (p *Planner) planUnits(ctx context.Context, candidates []*candidate, selection Selection, diagnostics *[]renamer.Diagnostic) {
	for _, unit := range candidates {
		if !unit.included {
			continue
		}
		category := unit.category
		if !selection.File {
			category.Templates.File = ""
		}
		folderBase := ""
		folderValue := ""
		if selection.Folder && unit.folderName != "" {
			folderValue = unit.folderName
			if unit.titlePath != filepath.Clean(unit.categoryRoot) && unit.folderName != filepath.Base(unit.titlePath) {
				folderBase = unit.folderName
			}
		}
		plan, err := (&direct.Planner{Config: p.Config, Cache: p.Cache}).PlanUnit(ctx, direct.UnitRequest{
			Category: category, MediaPath: unit.mediaPath, NFOPath: unit.nfoPath,
			TitleFolder: filepath.Base(unit.titlePath), Document: unit.document, Documents: unit.documents,
			Association: unit.association, FolderNFOBase: folderBase, FolderValue: folderValue,
			Refresh: unit.refresh,
		})
		if err != nil {
			*diagnostics = append(*diagnostics, renamer.Diagnostic{Kind: renamer.DiagnosticError, Path: unit.mediaPath, Message: err.Error()})
			unit.included = false
			continue
		}
		unit.unitPlan = plan
	}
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
		if selection.Folder && unit.titlePath != filepath.Clean(unit.categoryRoot) && unit.folderName != "" && unit.folderName != filepath.Base(unit.titlePath) {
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

func collisionOwners(operations []renameOwner) (map[int]struct{}, error) {
	paths := make([]direct.RenamePath, 0, len(operations))
	for _, rename := range operations {
		paths = append(paths, direct.RenamePath{
			Source: rename.operation.OldPath, Target: rename.operation.NewPath, Directory: rename.directory,
		})
	}
	groups, err := direct.FindRenameCollisions(paths)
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
