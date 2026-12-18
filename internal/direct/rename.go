package direct

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"rename-tool/internal/fsstate"
)

type fileRename struct {
	source    string
	target    string
	operation int
}

type fileState struct {
	info os.FileInfo
}

type renamePlan struct {
	steps        []fileRename
	sources      map[string]fileState
	beforeRename func()
}

func planRenames(input []fileRename) (*renamePlan, error) {
	plan := &renamePlan{sources: make(map[string]fileState)}
	var work []fileRename
	for _, rename := range input {
		source, err := filepath.Abs(rename.source)
		if err != nil {
			return nil, err
		}
		target, err := filepath.Abs(rename.target)
		if err != nil {
			return nil, err
		}
		rename.source = filepath.Clean(source)
		rename.target = filepath.Clean(target)
		if rename.source == rename.target {
			continue
		}
		if filepath.Dir(rename.source) != filepath.Dir(rename.target) {
			return nil, fmt.Errorf("rename %s to %s changes parent directory", rename.source, rename.target)
		}
		info, err := fsstate.RegularFile(rename.source)
		if err != nil {
			return nil, fmt.Errorf("rename source: %w", err)
		}
		for existing, state := range plan.sources {
			if existing == rename.source || os.SameFile(state.info, info) {
				return nil, fmt.Errorf("duplicate rename source %s", rename.source)
			}
		}
		plan.sources[rename.source] = fileState{info: info}
		work = append(work, rename)
	}

	targetOwners := make(map[string]string, len(work))
	for _, rename := range work {
		key := strings.ToLower(rename.target)
		if owner, exists := targetOwners[key]; exists {
			return nil, fmt.Errorf("rename sources %s and %s target the same case-insensitive path %s", owner, rename.source, rename.target)
		}
		targetOwners[key] = rename.source
	}
	for _, rename := range work {
		if err := validatePlannedTarget(rename, plan.sources); err != nil {
			return nil, err
		}
	}

	steps, err := orderRenameSteps(work)
	if err != nil {
		return nil, err
	}
	plan.steps = steps
	return plan, nil
}

func validatePlannedTarget(rename fileRename, sources map[string]fileState) error {
	info, err := os.Lstat(rename.target)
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
		steps = append(steps, fileRename{source: work[cycle].source, target: temporary, operation: -1})
		work[cycle].source = temporary
	}

	pending := append([]fileRename(nil), work...)
	for len(pending) != 0 {
		progressed := false
		for i, rename := range pending {
			if renameTargetBlocked(rename.target, pending) {
				continue
			}
			steps = append(steps, rename)
			pending = append(pending[:i], pending[i+1:]...)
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
	for i, rename := range work {
		for j, source := range work {
			if strings.EqualFold(rename.target, source.source) {
				next[i] = j
				break
			}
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

func renameTargetBlocked(target string, pending []fileRename) bool {
	for _, rename := range pending {
		if strings.EqualFold(target, rename.source) {
			return true
		}
	}
	return false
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
		info, err := fsstate.RegularFile(path)
		if err != nil {
			return fmt.Errorf("validate rename source %s: %w", path, err)
		}
		if !fsstate.Same(state.info, info) {
			return fmt.Errorf("rename source %s changed after planning", path)
		}
	}
	return nil
}

func (p *renamePlan) refreshSource(path string) error {
	info, err := fsstate.RegularFile(path)
	if err != nil {
		return err
	}
	p.sources[filepath.Clean(path)] = fileState{info: info}
	return nil
}

func (p *renamePlan) apply(onOperation func(int)) error {
	if err := p.validateSources(); err != nil {
		return err
	}
	for _, step := range p.steps {
		if err := applyRenameStep(step, p.sources, p.beforeRename); err != nil {
			return err
		}
		if step.operation >= 0 && onOperation != nil {
			onOperation(step.operation)
		}
	}
	return nil
}

func applyRenameStep(step fileRename, sources map[string]fileState, beforeRename func()) error {
	info, err := fsstate.RegularFile(step.source)
	if err != nil {
		return fmt.Errorf("apply rename source %s: %w", step.source, err)
	}
	if state, exists := sources[step.source]; exists && !fsstate.Same(state.info, info) {
		return fmt.Errorf("rename source %s changed after planning", step.source)
	}
	if _, err := os.Lstat(step.target); err == nil {
		return fmt.Errorf("rename target %s appeared before apply", step.target)
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("inspect rename target %s: %w", step.target, err)
	}
	if beforeRename != nil {
		beforeRename()
	}
	if err := renameFileNoReplace(step.source, step.target); err != nil {
		return fmt.Errorf("atomic no-replace rename %s to %s: %w", step.source, step.target, err)
	}
	movedInfo, err := fsstate.RegularFile(step.target)
	if err != nil {
		return fmt.Errorf("validate renamed target %s: %w", step.target, err)
	}
	if !fsstate.Same(info, movedInfo) {
		if rollbackErr := renameFileNoReplace(step.target, step.source); rollbackErr != nil {
			return fmt.Errorf("rename source %s changed at apply; rollback to source failed: %w", step.source, rollbackErr)
		}
		return fmt.Errorf("rename source %s changed at apply; unvalidated target was rolled back", step.source)
	}
	return nil
}
