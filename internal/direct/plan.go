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
	Core        renamer.Plan
	updates     []nfoUpdate
	fileRenames []fileRename
	renames     *renamePlan
	seasons     *renamePlan
	titles      *renamePlan
}

// NFOAssociation determines how an associated media NFO behaves during file/folder renames.
type NFOAssociation int

const (
	// NFOSidecar follows the media basename.
	NFOSidecar NFOAssociation = iota
	// NFOFixed remains movie.nfo and only moves with its parent folder.
	NFOFixed
	// NFOFolderNamed changes basename only when its title folder is renamed.
	NFOFolderNamed
)

// UnitRequest supplies an already-associated media unit to the shared planner.
type UnitRequest struct {
	Category      config.Category
	MediaPath     string
	NFOPath       string
	TitleFolder   string
	Document      *nfo.Document
	Documents     map[string]*nfo.Document
	Association   NFOAssociation
	FolderNFOBase string
	FolderValue   string
	// Refresh, when non-nil, is a probe result already computed by a batch
	// prepass; unit planning then does not probe again.
	Refresh *probe.RefreshResult
}

type mediaUnit struct {
	category          config.Category
	mediaPath         string
	nfoPath           string
	titleFolder       string
	companionSuffixes []string
	document          *nfo.Document
	values            render.Values
	association       NFOAssociation
	folderNFOBase     string
	refresh           *probe.RefreshResult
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
	return p.planUnit(ctx, unit)
}

// PlanUnit plans one batch- or direct-associated unit without rediscovery.
func (p *Planner) PlanUnit(ctx context.Context, request UnitRequest) (*Plan, error) {
	if p == nil || p.Config == nil {
		return nil, fmt.Errorf("unit planner requires configuration")
	}
	if request.Document == nil || request.Document.Root() == nil {
		return nil, fmt.Errorf("unit planner requires an NFO document")
	}
	documents := request.Documents
	if documents == nil {
		documents = map[string]*nfo.Document{request.Document.Root().Name.Local: request.Document}
	}
	unit := &mediaUnit{
		category:          request.Category,
		mediaPath:         request.MediaPath,
		nfoPath:           request.NFOPath,
		titleFolder:       request.TitleFolder,
		companionSuffixes: append([]string(nil), p.Config.CompanionSuffixes...),
		document:          request.Document,
		association:       request.Association,
		folderNFOBase:     request.FolderNFOBase,
		refresh:           request.Refresh,
		values: render.Values{
			Documents:      documents,
			Media:          request.Document,
			ExistingFolder: request.TitleFolder,
			FolderValue:    request.FolderValue,
		},
	}
	return p.planUnit(ctx, unit)
}

func (p *Planner) planUnit(ctx context.Context, unit *mediaUnit) (*Plan, error) {
	if unit.category.Templates.File == "" {
		return planWithoutFileOperation(unit)
	}
	var refresh probe.RefreshResult
	if unit.refresh != nil {
		refresh = *unit.refresh
	} else {
		if p.Cache == nil {
			return nil, fmt.Errorf("direct planner requires probe cache")
		}
		var err error
		refresh, err = p.Cache.Update(ctx, unit.document, unit.mediaPath, p.Config.Probe.Refresh)
		if err != nil {
			return nil, fmt.Errorf("plan direct media %s: %w", unit.mediaPath, err)
		}
	}
	if unit.values.FolderValue == "" && render.UsesFolderAlias(unit.category.Templates.File) && unit.category.Templates.Folder != "" {
		renderedFolder, err := render.RenderFolder(unit.category.Templates.Folder, unit.values)
		if err != nil {
			return nil, fmt.Errorf("render final folder alias for %s: %w", unit.mediaPath, err)
		}
		folderCleaner, err := cleanup.New(unit.category.Cleanup.Folder)
		if err != nil {
			return nil, fmt.Errorf("configure folder cleanup for %s: %w", unit.mediaPath, err)
		}
		unit.values.FolderValue, err = folderCleaner.Clean(renderedFolder)
		if err != nil {
			return nil, fmt.Errorf("clean final folder alias for %s: %w", unit.mediaPath, err)
		}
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

func planWithoutFileOperation(unit *mediaUnit) (*Plan, error) {
	plan := &Plan{}
	if unit.refresh != nil && unit.refresh.Changed {
		plan.Core.Operations = append(plan.Core.Operations, renamer.Operation{
			Kind: renamer.OperationNFOUpdate, OldPath: unit.nfoPath, NewPath: unit.nfoPath,
		})
		plan.updates = append(plan.updates, nfoUpdate{path: unit.nfoPath, document: unit.document, operation: 0})
	}
	if unit.association == NFOFolderNamed && unit.folderNFOBase != "" {
		target := filepath.Join(filepath.Dir(unit.nfoPath), unit.folderNFOBase+".nfo")
		if filepath.Clean(target) != filepath.Clean(unit.nfoPath) {
			operation := len(plan.Core.Operations)
			plan.Core.Operations = append(plan.Core.Operations, renamer.Operation{
				Kind: renamer.OperationRename, OldPath: unit.nfoPath, NewPath: target,
			})
			plan.fileRenames = []fileRename{{source: unit.nfoPath, target: target, operation: operation}}
		}
	}
	renames, err := planRenames(plan.fileRenames)
	if err != nil {
		return nil, err
	}
	plan.renames = renames
	return plan, nil
}

func (p *Planner) resolveUnit(input string) (*mediaUnit, error) {
	category, root, err := SelectCategory(p.Config, input)
	if err != nil {
		return nil, err
	}
	mediaPath, nfoPath, err := resolveInput(input, category.MediaExtensions)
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
	case config.KindMovie, config.KindMusicVideo:
		expectedRoot := "movie"
		if category.Kind == config.KindMusicVideo {
			expectedRoot = "musicvideo"
		}
		if document.Root().Name.Local != expectedRoot {
			return nil, fmt.Errorf("direct %s NFO %s has root %q", category.Kind, nfoPath, document.Root().Name.Local)
		}
		unit.titleFolder = filepath.Base(filepath.Dir(mediaPath))
		unit.values.Documents[expectedRoot] = document
	case config.KindTV, config.KindShow:
		if document.Root().Name.Local != "episodedetails" {
			return nil, fmt.Errorf("direct episode NFO %s has root %q", nfoPath, document.Root().Name.Local)
		}
		if err := ValidateSingleEpisode(document); err != nil {
			return nil, fmt.Errorf("episode NFO %s: %w", nfoPath, err)
		}
		showRoot, showDocument, err := FindShowDocument(root, filepath.Dir(mediaPath))
		if err != nil {
			return nil, err
		}
		unit.titleFolder = filepath.Base(showRoot)
		unit.values.Documents["tvshow"] = showDocument
		unit.values.Documents["episodedetails"] = document
	default:
		return nil, fmt.Errorf("direct kind %q is out of scope", category.Kind)
	}
	unit.values.ExistingFolder = unit.titleFolder
	return unit, nil
}

// SelectCategory returns the unique longest configured root containing input.
func SelectCategory(cfg *config.Config, input string) (config.Category, string, error) {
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
			if !PathWithin(root, absolute) {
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

// PathWithin reports whether path is root or one of its descendants.
func PathWithin(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// ValidateSingleEpisode rejects legacy multi-episode numbering contexts.
func ValidateSingleEpisode(document *nfo.Document) error {
	for _, name := range []string{"season", "episode"} {
		if len(document.Root().ChildrenNamed(name)) > 1 {
			return fmt.Errorf("multiple %s values are unsupported or ambiguous", name)
		}
	}
	return nil
}

// FindShowDocument finds the nearest tvshow.nfo up to a configured root.
func FindShowDocument(root, mediaDirectory string) (string, *nfo.Document, error) {
	for current := filepath.Clean(mediaDirectory); PathWithin(root, current); current = filepath.Dir(current) {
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
	return "", nil, fmt.Errorf("episode requires tvshow.nfo between %s and %s: %w", mediaDirectory, root, os.ErrNotExist)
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
	switch unit.association {
	case NFOSidecar:
		addRename(unit.nfoPath, filepath.Join(filepath.Dir(unit.nfoPath), newStem+".nfo"))
	case NFOFolderNamed:
		if unit.folderNFOBase != "" {
			addRename(unit.nfoPath, filepath.Join(filepath.Dir(unit.nfoPath), unit.folderNFOBase+".nfo"))
		}
	case NFOFixed:
	}
	companions, err := discoverCompanions(unit.mediaPath, unit.nfoPath, oldStem, newStem, unit.companionSuffixes)
	if err != nil {
		return nil, err
	}
	for _, companion := range companions {
		addRename(companion.source, companion.target)
	}
	plan.fileRenames = renames
	renameState, err := planRenames(renames)
	if err != nil {
		return nil, fmt.Errorf("plan direct renames for %s: %w", unit.mediaPath, err)
	}
	plan.renames = renameState
	return plan, nil
}

// FolderRename describes an existing season or title-directory basename change.
type FolderRename struct {
	Source string
	Target string
}

// CombinePlans merges independent units into ordered file, season, and title
// phases and validates collisions across the complete operation set.
func CombinePlans(unitPlans []*Plan, seasonFolders, titleFolders []FolderRename) (*Plan, error) {
	combined := &Plan{}
	var files, seasons, titles, all []fileRename
	appendRename := func(rename fileRename, destination *[]fileRename) {
		operation := len(combined.Core.Operations)
		combined.Core.Operations = append(combined.Core.Operations, renamer.Operation{
			Kind: renamer.OperationRename, OldPath: rename.source, NewPath: rename.target,
		})
		rename.operation = operation
		*destination = append(*destination, rename)
		all = append(all, rename)
	}
	for _, unit := range unitPlans {
		for _, update := range unit.updates {
			operation := len(combined.Core.Operations)
			combined.Core.Operations = append(combined.Core.Operations, renamer.Operation{
				Kind: renamer.OperationNFOUpdate, OldPath: update.path, NewPath: update.path,
			})
			combined.updates = append(combined.updates, nfoUpdate{path: update.path, document: update.document, operation: operation})
		}
		for _, rename := range unit.fileRenames {
			appendRename(rename, &files)
		}
	}
	for _, folder := range seasonFolders {
		appendRename(fileRename{source: folder.Source, target: folder.Target, directory: true}, &seasons)
	}
	for _, folder := range titleFolders {
		appendRename(fileRename{source: folder.Source, target: folder.Target, directory: true}, &titles)
	}
	if _, err := planRenames(all); err != nil {
		return nil, fmt.Errorf("validate combined rename collisions: %w", err)
	}
	var err error
	combined.renames, err = planRenames(files)
	if err != nil {
		return nil, err
	}
	combined.seasons, err = planRenames(seasons)
	if err != nil {
		return nil, err
	}
	combined.titles, err = planRenames(titles)
	if err != nil {
		return nil, err
	}
	combined.fileRenames = files
	return combined, nil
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

// Apply performs validated NFO updates, file renames, season folders, then title folders.
func (p *Plan) Apply() (renamer.ApplyResult, error) {
	var result renamer.ApplyResult
	if p == nil || p.renames == nil {
		return result, fmt.Errorf("apply direct plan: uninitialized plan")
	}
	phases := []*renamePlan{p.renames, p.seasons, p.titles}
	for _, phase := range phases {
		if phase != nil {
			if err := phase.validateSources(); err != nil {
				return result, err
			}
		}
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
	for _, phase := range phases {
		if phase == nil {
			continue
		}
		if err := phase.apply(func(operation int) {
			result.Completed = append(result.Completed, p.Core.Operations[operation])
		}); err != nil {
			return result, err
		}
	}
	return result, nil
}
