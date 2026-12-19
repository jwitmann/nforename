package direct

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rename-tool/internal/cleanup"
	"rename-tool/internal/fsstate"
)

type fileRename struct {
	source     string
	target     string
	operation  int
	directory  bool
	inputIndex int
}

type fileState struct {
	info      os.FileInfo
	directory bool
}

type renamePlan struct {
	steps   []fileRename
	sources map[string]fileState
}

// RenamePath is one source/target pair for structured collision inspection.
type RenamePath struct {
	Source    string
	Target    string
	Directory bool
}

// RenameCollision identifies colliding operation indexes in a RenamePath slice.
type RenameCollision struct {
	Operations []int
	Reason     string
}

// FindRenameCollisions exposes the same source/target validation used by apply.
func FindRenameCollisions(input []RenamePath) ([]RenameCollision, error) {
	return FindRenameCollisionsWithCache(input, nil)
}

// FindRenameCollisionsWithCache is FindRenameCollisions using a planning-only
// stat cache shared across a batch plan.
func FindRenameCollisionsWithCache(input []RenamePath, cache *fsstate.Cache) ([]RenameCollision, error) {
	renames := make([]fileRename, 0, len(input))
	for i, rename := range input {
		renames = append(renames, fileRename{source: rename.Source, target: rename.Target, directory: rename.Directory, inputIndex: i})
	}
	work, sources, collisions, err := prepareRenameSources(renames, cache)
	if err != nil {
		return nil, err
	}
	return append(collisions, targetCollisions(work, sources, cache)...), nil
}

func planRenames(input []fileRename) (*renamePlan, error) {
	return planRenamesWithCache(input, nil)
}

// planRenamesWithCache validates one rename set using an intermediate planning
// cache. Final plans must call it with a fresh cache (or nil).
func planRenamesWithCache(input []fileRename, cache *fsstate.Cache) (*renamePlan, error) {
	renames := append([]fileRename(nil), input...)
	for i := range renames {
		renames[i].inputIndex = i
	}
	work, sources, collisions, err := prepareRenameSources(renames, cache)
	if err != nil {
		return nil, err
	}
	collisions = append(collisions, targetCollisions(work, sources, cache)...)
	if len(collisions) != 0 {
		return nil, fmt.Errorf("%s", collisions[0].Reason)
	}
	steps, err := orderRenameSteps(work)
	if err != nil {
		return nil, err
	}
	return &renamePlan{steps: steps, sources: sources}, nil
}

func prepareRenameSources(input []fileRename, cache *fsstate.Cache) ([]fileRename, map[string]fileState, []RenameCollision, error) {
	sources := make(map[string]fileState)
	byIdentity := make(map[string][]int)
	var work []fileRename
	var collisions []RenameCollision
	for _, rename := range input {
		source, err := fsstate.CleanAbsolute(rename.source)
		if err != nil {
			return nil, nil, nil, err
		}
		target, err := fsstate.CleanAbsolute(rename.target)
		if err != nil {
			return nil, nil, nil, err
		}
		rename.source = source
		rename.target = target
		if len(filepath.Base(rename.target)) > cleanup.MaxComponentBytes {
			return nil, nil, nil, fmt.Errorf("rename target %s has a component longer than %d bytes", rename.target, cleanup.MaxComponentBytes)
		}
		if rename.source == rename.target {
			continue
		}
		if filepath.Dir(rename.source) != filepath.Dir(rename.target) {
			return nil, nil, nil, fmt.Errorf("rename %s to %s changes parent directory", rename.source, rename.target)
		}
		info, err := renameSourceInfoCached(rename, cache)
		if err != nil {
			return nil, nil, nil, fmt.Errorf("rename source: %w", err)
		}
		if identity, ok := fsstate.Identity(info); ok {
			for _, existingIndex := range byIdentity[identity] {
				existing := work[existingIndex]
				collisions = append(collisions, RenameCollision{Operations: []int{existing.inputIndex, rename.inputIndex}, Reason: "duplicate rename source " + rename.source})
			}
			byIdentity[identity] = append(byIdentity[identity], len(work))
		} else {
			for _, existing := range work {
				if existing.source == rename.source || os.SameFile(sources[existing.source].info, info) {
					collisions = append(collisions, RenameCollision{Operations: []int{existing.inputIndex, rename.inputIndex}, Reason: "duplicate rename source " + rename.source})
				}
			}
		}
		sources[rename.source] = fileState{info: info, directory: rename.directory}
		work = append(work, rename)
	}
	return work, sources, collisions, nil
}

func targetCollisions(work []fileRename, sources map[string]fileState, cache *fsstate.Cache) []RenameCollision {
	var collisions []RenameCollision
	targetOwners := make(map[string]int, len(work))
	for _, rename := range work {
		key := strings.ToLower(rename.target)
		if owner, exists := targetOwners[key]; exists {
			collisions = append(collisions, RenameCollision{Operations: []int{owner, rename.inputIndex}, Reason: "rename sources target the same case-insensitive path " + rename.target})
		}
		targetOwners[key] = rename.inputIndex
	}
	for _, rename := range work {
		if err := validatePlannedTarget(rename, sources, cache); err != nil {
			collisions = append(collisions, RenameCollision{Operations: []int{rename.inputIndex}, Reason: err.Error()})
		}
	}
	return collisions
}

func validatePlannedTarget(rename fileRename, sources map[string]fileState, cache *fsstate.Cache) error {
	info, err := cache.Lstat(rename.target)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect rename target %s: %w", rename.target, err)
	}
	for source, state := range sources {
		if os.SameFile(state.info, info) {
			if source == rename.source && !strings.EqualFold(rename.source, rename.target) {
				return fmt.Errorf("rename target %s is a non-case alias of its source", rename.target)
			}
			return nil
		}
	}
	return fmt.Errorf("rename target %s already exists and is unrelated", rename.target)
}

func orderRenameSteps(work []fileRename) ([]fileRename, error) {
	used := make(map[string]struct{}, len(work)*2)
	for _, rename := range work {
		used[strings.ToLower(rename.source)] = struct{}{}
		used[strings.ToLower(rename.target)] = struct{}{}
	}
	var steps []fileRename
	temporaryCounter := 0
	for {
		next := renameDependencies(work)
		cycle := findRenameCycle(next)
		if cycle < 0 {
			break
		}
		temporary, err := unusedTemporaryName(work[cycle].source, used, &temporaryCounter)
		if err != nil {
			return nil, err
		}
		steps = append(steps, fileRename{source: work[cycle].source, target: temporary, operation: -1, directory: work[cycle].directory})
		work[cycle].source = temporary
	}

	pending := append([]fileRename(nil), work...)
	blocked := make(map[string]int, len(pending))
	for _, rename := range pending {
		blocked[strings.ToLower(rename.source)]++
	}
	for len(pending) != 0 {
		progressed := false
		for i, rename := range pending {
			if blocked[strings.ToLower(rename.target)] > 0 {
				continue
			}
			steps = append(steps, rename)
			pending = append(pending[:i], pending[i+1:]...)
			key := strings.ToLower(rename.source)
			if blocked[key]--; blocked[key] == 0 {
				delete(blocked, key)
			}
			progressed = true
			break
		}
		if !progressed {
			return nil, fmt.Errorf("rename dependency graph contains an unresolved cycle")
		}
	}
	return steps, nil
}

func renameDependencies(work []fileRename) []int {
	next := make([]int, len(work))
	for i := range next {
		next[i] = -1
	}
	sourceIndex := make(map[string]int, len(work))
	for i, rename := range work {
		key := strings.ToLower(rename.source)
		if _, exists := sourceIndex[key]; !exists {
			sourceIndex[key] = i
		}
	}
	for i, rename := range work {
		if j, exists := sourceIndex[strings.ToLower(rename.target)]; exists {
			next[i] = j
		}
	}
	return next
}

func findRenameCycle(next []int) int {
	state := make([]int, len(next))
	var visit func(int) int
	visit = func(current int) int {
		if current < 0 || state[current] == 2 {
			return -1
		}
		if state[current] == 1 {
			return current
		}
		state[current] = 1
		cycle := visit(next[current])
		state[current] = 2
		return cycle
	}
	for i := range next {
		if cycle := visit(i); cycle >= 0 {
			return cycle
		}
	}
	return -1
}

func unusedTemporaryName(source string, used map[string]struct{}, counter *int) (string, error) {
	for {
		name := filepath.Join(filepath.Dir(source), fmt.Sprintf(".rename-tool-tmp-%d", *counter))
		*counter++
		key := strings.ToLower(name)
		if _, exists := used[key]; exists {
			continue
		}
		if _, err := os.Lstat(name); err == nil || !os.IsNotExist(err) {
			continue
		}
		used[key] = struct{}{}
		return name, nil
	}
}

func (p *renamePlan) validateSources() error {
	for path, state := range p.sources {
		info, err := renameStateInfo(path, state.directory)
		if err != nil {
			return fmt.Errorf("validate rename source %s: %w", path, err)
		}
		if !sameRenameState(state, info) {
			return fmt.Errorf("rename source %s changed after planning", path)
		}
	}
	return nil
}

func (p *renamePlan) refreshSource(path string) error {
	path = filepath.Clean(path)
	state := p.sources[path]
	info, err := renameStateInfo(path, state.directory)
	if err != nil {
		return err
	}
	p.sources[path] = fileState{info: info, directory: state.directory}
	return nil
}

func (p *renamePlan) apply(onOperation func(int)) error {
	if err := p.validateSources(); err != nil {
		return err
	}
	for _, step := range p.steps {
		if err := applyRenameStep(step, p.sources); err != nil {
			return err
		}
		if step.operation >= 0 && onOperation != nil {
			onOperation(step.operation)
		}
	}
	return nil
}

func applyRenameStep(step fileRename, sources map[string]fileState) error {
	info, err := renameSourceInfo(step)
	if err != nil {
		return fmt.Errorf("apply rename source %s: %w", step.source, err)
	}
	if state, exists := sources[step.source]; exists && !sameRenameState(state, info) {
		return fmt.Errorf("rename source %s changed after planning", step.source)
	}
	if _, err := os.Lstat(step.target); err == nil {
		return fmt.Errorf("rename target %s appeared before apply", step.target)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect rename target %s: %w", step.target, err)
	}
	if err := os.Rename(step.source, step.target); err != nil {
		return fmt.Errorf("rename %s to %s: %w", step.source, step.target, err)
	}
	return nil
}

func renameSourceInfo(rename fileRename) (os.FileInfo, error) {
	return renameStateInfo(rename.source, rename.directory)
}

func renameSourceInfoCached(rename fileRename, cache *fsstate.Cache) (os.FileInfo, error) {
	if rename.directory {
		return cache.Directory(rename.source)
	}
	return cache.RegularFile(rename.source)
}

func renameStateInfo(path string, directory bool) (os.FileInfo, error) {
	if directory {
		return fsstate.Directory(path)
	}
	return fsstate.RegularFile(path)
}

func sameRenameState(state fileState, current os.FileInfo) bool {
	if state.directory {
		// Planned child renames legitimately change a directory's size/mtime.
		return os.SameFile(state.info, current) && state.info.Mode() == current.Mode()
	}
	return fsstate.Same(state.info, current)
}
