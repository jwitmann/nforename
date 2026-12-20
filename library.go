// Package nforename is the public library facade over nforename's
// internal direct and batch planners. Planning never writes; call Apply on
// the returned Plan to execute it (the CLI's --dry-run is Plan without Apply).
package nforename

import (
	"context"
	"fmt"
	"os"
	"reflect"
	"sync/atomic"

	"nforename/internal/batch"
	"nforename/internal/config"
	"nforename/internal/direct"
	"nforename/internal/probe"
	"nforename/renamer"
)

// Planner plans direct and batch renames from one loaded configuration.
type Planner struct {
	config *config.Config
	cache  *probe.Cache
}

// Selection chooses batch operation levels; it is the public contract type
// from renamer. The zero value runs no operations; call BatchDefaults for the
// configured default selection.
type Selection = renamer.Selection

// DefaultConfigPath is the configuration path used when none is given.
const DefaultConfigPath = config.DefaultPath

// Plan is a planned direct or combined batch operation set. Operations are
// exposed as a copy; Apply executes the immutable plan in planner order.
type Plan struct {
	operations []renamer.Operation

	apply   func() (renamer.ApplyResult, error)
	applied atomic.Bool
}

// Operations returns a copy of the planned user-visible operations.
func (p *Plan) Operations() []renamer.Operation {
	if p == nil {
		return nil
	}
	return append([]renamer.Operation(nil), p.operations...)
}

// Apply executes the plan once and reports completed operations. A Plan is
// single-use even when Apply fails partway; create a new Plan to retry.
func (p *Plan) Apply() (renamer.ApplyResult, error) {
	if p == nil || p.apply == nil {
		return renamer.ApplyResult{}, fmt.Errorf("uninitialized plan")
	}
	if !p.applied.CompareAndSwap(false, true) {
		return renamer.ApplyResult{}, fmt.Errorf("plan already applied")
	}
	return p.apply()
}

// NewPlanner loads configuration from configPath (empty means the default
// path) and requires that file to exist. A nil prober builds the configured
// ffprobe command unless probe refresh is never, in which case no prober is
// built; a non-nil prober is wrapped in the configured worker limiter. A
// typed-nil prober is rejected.
func NewPlanner(configPath string, prober renamer.Prober) (*Planner, error) {
	resolved := configPath
	if resolved == "" {
		resolved = config.DefaultPath
	}
	if _, err := os.Stat(resolved); err != nil {
		return nil, fmt.Errorf("load config %s: %w", resolved, err)
	}
	cfg, err := config.Load(resolved)
	if err != nil {
		return nil, err
	}
	if prober != nil && isNilValue(prober) {
		return nil, fmt.Errorf("prober must not be a typed nil; pass nil for the configured ffprobe command")
	}
	cache, err := probe.NewConfiguredCache(cfg, prober)
	if err != nil {
		return nil, err
	}
	return &Planner{config: cfg, cache: cache}, nil
}

// PlanDirect plans one exact NFO/media/basename input without writing.
func (p *Planner) PlanDirect(ctx context.Context, input string) (*Plan, error) {
	if p == nil || p.config == nil {
		return nil, fmt.Errorf("uninitialized planner")
	}
	if ctx == nil {
		return nil, fmt.Errorf("plan direct requires a non-nil context")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	planned, err := (&direct.Planner{Config: p.config, Cache: p.cache}).Plan(ctx, input)
	if err != nil {
		return nil, err
	}
	return wrapPlan(planned), nil
}

// PlanTarget resolves one NFO/media/basename target without writing and
// applies the selected folder, season, and file operations to that unit.
func (p *Planner) PlanTarget(ctx context.Context, input string, selection Selection) (*Plan, []renamer.Diagnostic, error) {
	if p == nil || p.config == nil {
		return nil, nil, fmt.Errorf("uninitialized planner")
	}
	if ctx == nil {
		return nil, nil, fmt.Errorf("plan target requires a non-nil context")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	planned, diagnostics, err := (&batch.Planner{Config: p.config, Cache: p.cache}).PlanTarget(ctx, input, batch.Selection(selection))
	if err != nil {
		return nil, nil, err
	}
	return wrapPlan(planned.UnitPlan), diagnostics, nil
}

// PlanTargets resolves one or more exact NFO/media/basename inputs without
// writing and applies the selected folder, season, and file operations to all
// valid targets as one combined plan. Per-target resolution errors are
// returned as diagnostics.
func (p *Planner) PlanTargets(ctx context.Context, inputs []string, selection Selection) (*Plan, []renamer.Diagnostic, error) {
	if p == nil || p.config == nil {
		return nil, nil, fmt.Errorf("uninitialized planner")
	}
	if ctx == nil {
		return nil, nil, fmt.Errorf("plan targets requires a non-nil context")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	planned, diagnostics, err := (&batch.Planner{Config: p.config, Cache: p.cache}).PlanTargets(ctx, inputs, batch.Selection(selection))
	if err != nil {
		return nil, nil, err
	}
	return wrapPlan(planned.UnitPlan), diagnostics, nil
}

// BatchDefaults returns the operations selected by the loaded configuration
// when no operation flags are given.
func (p *Planner) BatchDefaults() Selection {
	if p == nil || p.config == nil {
		return Selection{}
	}
	return Selection{Folder: p.config.Batch.Folder, Season: p.config.Batch.Season, File: p.config.Batch.File}
}

// PlanBatch plans configured roots or an explicit path without writing. An
// empty root scans all configured category roots; a non-empty root scans that
// path directly, with configured roots used only as a fallback default.
func (p *Planner) PlanBatch(ctx context.Context, root string, selection Selection) (*Plan, []renamer.Diagnostic, error) {
	if p == nil || p.config == nil {
		return nil, nil, fmt.Errorf("uninitialized planner")
	}
	if ctx == nil {
		return nil, nil, fmt.Errorf("plan batch requires a non-nil context")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	planned, err := (&batch.Planner{Config: p.config, Cache: p.cache}).Plan(ctx, root, batch.Selection(selection))
	if err != nil {
		return nil, nil, err
	}
	return wrapPlan(planned.UnitPlan), planned.Diagnostics, nil
}

// PlanBatchRoots plans one or more explicit roots without writing as one
// combined batch pass. Empty roots scan all configured category roots.
func (p *Planner) PlanBatchRoots(ctx context.Context, roots []string, selection Selection) (*Plan, []renamer.Diagnostic, error) {
	if p == nil || p.config == nil {
		return nil, nil, fmt.Errorf("uninitialized planner")
	}
	if ctx == nil {
		return nil, nil, fmt.Errorf("plan batch roots requires a non-nil context")
	}
	if err := ctx.Err(); err != nil {
		return nil, nil, err
	}
	planned, err := (&batch.Planner{Config: p.config, Cache: p.cache}).PlanRoots(ctx, roots, batch.Selection(selection))
	if err != nil {
		return nil, nil, err
	}
	return wrapPlan(planned.UnitPlan), planned.Diagnostics, nil
}

func wrapPlan(planned *direct.Plan) *Plan {
	if planned == nil {
		return nil
	}
	return &Plan{operations: append([]renamer.Operation(nil), planned.Core.Operations...), apply: planned.Apply}
}

func isNilValue(value any) bool {
	reflected := reflect.ValueOf(value)
	switch reflected.Kind() {
	case reflect.Chan, reflect.Func, reflect.Interface, reflect.Map, reflect.Pointer, reflect.Slice:
		return reflected.IsNil()
	default:
		return false
	}
}
