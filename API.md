# nforename Go Library API

`nforename` is both a CLI and an importable Go library. The public library
surface is split into two packages:

```go
import (
    "nforename"         // package nforename: facade Planner, Plan, Selection
    "nforename/renamer" // package renamer: leaf contracts and operation types
)
```

The root package is the compose-and-apply facade. `nforename/renamer` contains
the leaf types shared with planners and custom probers. Internal planning,
config, NFO, probe, and cleanup implementations are not public API.

## Quick start

```go
package main

import (
    "context"
    "fmt"
    "os"

    "nforename"
)

func main() {
    planner, err := nforename.NewPlanner("config/config.json", nil)
    if err != nil {
        fmt.Fprintln(os.Stderr, "config:", err)
        os.Exit(1)
    }

    plan, err := planner.PlanDirect(
        context.Background(),
        "/path/to/Example/Example.mkv",
    )
    if err != nil {
        fmt.Fprintln(os.Stderr, "plan:", err)
        os.Exit(1)
    }

    // Dry-run inspection: do not call Apply.
    for _, operation := range plan.Operations() {
        fmt.Println(operation.Kind, operation.OldPath, operation.NewPath)
    }

    result, err := plan.Apply()
    if err != nil {
        // result.Completed lists operations completed before the failure.
        fmt.Fprintln(os.Stderr, "apply:", err, result.Completed)
        os.Exit(1)
    }
    fmt.Printf("completed %d operations\n", len(result.Completed))
}
```

## Public surface

| Symbol | Kind | Purpose |
|---|---|---|
| `nforename.NewPlanner(configPath string, prober renamer.Prober) (*Planner, error)` | constructor | Load strict config and prepare the prober/cache |
| `(*Planner).PlanDirect(ctx, input) (*Plan, error)` | method | File-operation-only plan for one exact NFO/media/basename target |
| `(*Planner).PlanTarget(ctx, input, selection) (*Plan, []renamer.Diagnostic, error)` | method | Selected folder/season/file operations for one exact target |
| `(*Planner).PlanTargets(ctx, inputs, selection) (*Plan, []renamer.Diagnostic, error)` | method | Combined plan for one or more exact targets |
| `(*Planner).PlanBatch(ctx, root, selection) (*Plan, []renamer.Diagnostic, error)` | method | Batch scan and plan for a root or configured roots |
| `(*Planner).PlanBatchRoots(ctx, roots, selection) (*Plan, []renamer.Diagnostic, error)` | method | Batch scan and plan for one or more explicit roots |
| `(*Planner).BatchDefaults() Selection` | method | Configured default operation selection |
| `(*Plan).Operations() []renamer.Operation` | method | Copy of the immutable planned action list |
| `(*Plan).Apply() (renamer.ApplyResult, error)` | method | Execute the plan once |
| `nforename.DefaultConfigPath` | constant | Default config path (`config/config.json`) |
| `nforename.Selection` | alias of `renamer.Selection` | `Folder`, `Season`, `File` booleans |
| `renamer.Operation`, `renamer.OperationKind` | types | `OperationNFOUpdate` / `OperationRename` |
| `renamer.Diagnostic`, `renamer.DiagnosticKind` | types | `DiagnosticSkip` / `DiagnosticError` |
| `renamer.Prober`, `renamer.ProbeResult` | types | Custom media-probe boundary |

## Construction: `NewPlanner`

```go
func NewPlanner(configPath string, prober renamer.Prober) (*Planner, error)
```

- `configPath == ""` resolves to `DefaultConfigPath` (`config/config.json`).
- The selected configuration file must exist. Missing, malformed, or invalid
  configuration returns an error; the facade does not silently run an empty
  batch.
- The configuration parser is strict: exact JSON keys, no duplicate keys, no
  nulls, valid RE2 cleanup patterns, valid templates/extensions/probe
  settings.
- `prober == nil` builds the configured ffprobe command cache. If
  `probe.refresh` is `never`, no prober is built.
- A non-nil prober is wrapped by the configured worker limiter
  (`probe.workers`). A typed-nil prober is rejected.
- Constructor errors are configuration/setup errors; planning errors are
  returned by the plan methods.

## Planning methods

### `PlanDirect` — file operation only

```go
plan, err := planner.PlanDirect(ctx, input)
```

`input` is one exact NFO path, media path, or extensionless dotted/un-dotted
basename. Resolution rules:

- an NFO path resolves exactly one same-basename media file with a configured
  category extension;
- a media path resolves its exact same-basename NFO;
- a basename resolves `<basename>.nfo` and exactly one configured media match.

`PlanDirect` performs only the **file** operation (media, NFO sidecar, and
configured companions); it does not rename title or season folders. Major
resolution/validation failures return a non-nil error and no plan.

### `PlanTarget` — selected operations on one target

```go
plan, diagnostics, err := planner.PlanTarget(
    ctx,
    "/path/to/Show/Season 1/Episode.mkv",
    nforename.Selection{Folder: true, Season: true, File: true},
)
```

This is the operation-selectable single-target API. It uses the same target
resolution as `PlanDirect`, then applies the selected `Folder`, `Season`, and
`File` operations to that unit only. The selected levels mean:

- `Folder`: rename the title/show folder containing the media;
- `Season`: rename the existing season folder when applicable;
- `File`: rename media, mandatory NFO, and configured companions.

`nil`/empty selection runs no operations. Configured defaults are not applied
implicitly; call `planner.BatchDefaults()` when the library caller wants the
same default selection as the CLI with no operation flags.

The returned `diagnostics` are isolated item diagnostics (see
[Diagnostics](#diagnostics)); a target-resolution/configuration/context error
is returned as `err` instead.

### `PlanTargets` — combined selected operations for a target list

```go
plan, diagnostics, err := planner.PlanTargets(
    ctx,
    []string{
        "/path/to/Show/Season 1/Episode1.mkv",
        "/path/to/Show/Season 1/Episode2.mkv",
    },
    nforename.Selection{Folder: true, Season: true, File: true},
)
```

`PlanTargets` resolves every input with the exact target forms used by
`PlanTarget` (media path, same-basename NFO, or basename) and plans all valid
targets as one combined plan. It never scans sibling units and does not use
batch container-NFO fallbacks.

- Targets sharing a show/season are grouped; the title/season folder is renamed
  once and cross-target collisions/swaps are checked globally.
- A per-target resolution failure is returned as an `error` diagnostic while
  independent valid targets still enter the plan.
- Duplicate media targets (media/NFO/basename aliases or hardlinks) are processed
  once, preserving first-seen input order.
- `tvshow.nfo` remains a direct-target error; no-NFO media remains an error.
- Empty `inputs` returns an error; resolution/planning honors context
  cancellation.
- Reading/resolution and planning may run concurrently up to `cores`; `Apply` is
  one serial pass in combined plan order.

### `PlanBatch` — directory/configured-root batch planning

```go
plan, diagnostics, err := planner.PlanBatch(
    ctx,
    "/mnt/e/tvrip", // empty string scans configured category roots
    nforename.Selection{Folder: true, Season: true, File: true},
)
```

- `root == ""`: scan all configured category roots.
- `root != ""`: scan that explicit directory tree directly; configured roots
  are not a path gate.
- The selection controls which of the three operation levels are planned for
  every discovered unit.
- Valid units are planned even when unrelated units emit diagnostics/errors.
  Inspect `diagnostics` before choosing whether to call `Apply`.
- `PlanBatch` returns an error for fatal planning/setup problems; isolated bad
  units are reported in `diagnostics`.

### `PlanBatchRoots` — multiple explicit roots

```go
plan, diagnostics, err := planner.PlanBatchRoots(
    ctx,
    []string{"/mnt/e/movies", "/mnt/e/movies-archive"},
    nforename.Selection{Folder: true, File: true},
)
```

`PlanBatchRoots` scans one or more explicit directory roots as one batch pass.
An empty `roots` slice scans configured category roots, matching
`PlanBatch(ctx, "", selection)`. Every explicit root is validated before
planning; an invalid root returns a fatal error and no plan. Overlapping roots
and hardlinked files are processed once, and cross-unit collision detection spans
all roots. Per-root containment boundaries are preserved for folder operations.

### `BatchDefaults`

```go
defaults := planner.BatchDefaults()
```

Returns a `Selection` populated from the config's `batch.folder`,
`batch.season`, and `batch.file` values. A zero `Selection{}` always selects
nothing; defaults are applied only by callers that explicitly request them
(the CLI does this when no operation flags are present).

## Plan inspection and Apply

### `Plan.Operations`

```go
operations := plan.Operations()
```

Returns a fresh copy of the immutable operation list. Mutating the returned
slice has no effect on the plan. Each operation has:

```go
type Operation struct {
    Kind    renamer.OperationKind // nfo-update or rename
    OldPath string
    NewPath string
}
```

For `OperationNFOUpdate`, `OldPath` and `NewPath` are equal and identify the
NFO replaced atomically in place. Operation ordering follows apply order:
NFO updates, media/sidecar/companion renames, season-folder renames, then
title/show folder renames.

### `Plan.Apply`

```go
result, err := plan.Apply()
```

- `Apply` executes the plan and returns `renamer.ApplyResult{Completed: ...}`.
- A `Plan` is **single-use**. A second call returns `plan already applied`,
  even if the first call failed partway.
- A failure can leave completed operations in place; this API is deliberately
  not transactional and not context-cancelable after apply starts. Inspect
  `result.Completed` and the error, then construct a new plan from the current
  filesystem state to continue.
- Planning methods (`PlanDirect`, `PlanTarget`, `PlanTargets`, `PlanBatch`,
  `PlanBatchRoots`) are read-only and honor context cancellation; a canceled
  context returns `ctx.Err()`.
- `nil` contexts and nil planners are rejected with errors rather than panics.

## Diagnostics

```go
type DiagnosticKind string

const (
    DiagnosticSkip  DiagnosticKind = "skip"
    DiagnosticError DiagnosticKind = "error"
)

type Diagnostic struct {
    Kind    DiagnosticKind
    Path    string
    Message string
}
```

`DiagnosticSkip` represents an expected skip such as a missing required NFO;
`DiagnosticError` represents an item/plan failure for an isolated unit. A
non-nil plan may coexist with diagnostics, and its valid planned operations
remain applyable. The CLI prints diagnostics to stderr, applies valid plan
operations, and exits `1` if any error diagnostic was present; library callers
choose their own policy.

## Selection and operation semantics

```go
type Selection struct {
    Folder bool
    Season bool
    File   bool
}
```

- `Folder` may rename the media unit's title/show folder. It requires a
  nonblank folder template and a folder other than the explicit batch root.
- `Season` may rename an existing season directory for episodic media. It
  requires a nonblank season template and agreement across episode NFOs in
  that season directory.
- `File` renames the media basename and its NFO/companions according to the
  category file template.
- Blank templates disable the corresponding operation as a no-op.
- A zero selection plans no operations.

Category selection is by the mandatory NFO root/kind (`movie`, `tv`,
`musicvideo`); configured roots are default scan targets, not category gates
or containment gates. See [USER_MANUAL.md](USER_MANUAL.md) for configuration,
template, NFO association, and safety details.

## Custom probers

Implement `renamer.Prober` to supply controlled media information:

```go
type Prober interface {
    Probe(ctx context.Context, mediaPath string) (ProbeResult, error)
}
```

`ProbeResult` is the ffprobe-compatible JSON model used to build Kodi
`streamdetails`:

```go
type ProbeResult struct {
    Streams []ProbeStream `json:"streams"`
    Format  ProbeFormat   `json:"format"`
}
type ProbeFormat struct {
    Duration string `json:"duration"`
}
type ProbeStream struct {
    CodecName          string            `json:"codec_name"`
    CodecType          string            `json:"codec_type"`
    Width              int64             `json:"width"`
    Height             int64             `json:"height"`
    SampleAspectRatio  string            `json:"sample_aspect_ratio"`
    DisplayAspectRatio string            `json:"display_aspect_ratio"`
    Duration           string            `json:"duration"`
    Channels           int64             `json:"channels"`
    Tags               map[string]string `json:"tags"`
    Disposition        ProbeDisposition  `json:"disposition"`
}
type ProbeDisposition struct {
    AttachedPic int64 `json:"attached_pic"`
}
```

Custom prober requirements:

- honor context cancellation and deadlines;
- return one complete `ProbeResult` or an error;
- do not mutate media or NFO files;
- be safe for concurrent calls when `probe.workers > 1` (batch probing may call
  concurrently up to the configured worker limit).

Example fake prober:

```go
type fakeProber struct{}

func (fakeProber) Probe(ctx context.Context, mediaPath string) (renamer.ProbeResult, error) {
    if err := ctx.Err(); err != nil {
        return renamer.ProbeResult{}, err
    }
    return renamer.ProbeResult{
        Streams: []renamer.ProbeStream{
            {CodecType: "video", CodecName: "hevc", Width: 1920, Height: 1080},
            {CodecType: "audio", CodecName: "aac", Channels: 2},
        },
        Format: renamer.ProbeFormat{Duration: "1420.5"},
    }, nil
}

planner, err := nforename.NewPlanner("config/config.json", fakeProber{})
```

The configured ffprobe command remains the default when `nil` is passed; see
[USER_MANUAL.md](USER_MANUAL.md) for refresh policies and mapping details.

## Error and concurrency notes

- Configuration/setup errors come from `NewPlanner`.
- Target resolution errors and fatal planning errors come from the `Plan*`
  methods as `error`. `PlanTargets` isolates per-target resolution errors as
  `DiagnosticError` diagnostics instead; `PlanBatchRoots` validates all explicit
  roots fatally before planning.
- Isolated unit problems come back in `[]renamer.Diagnostic` for
  `PlanTarget`/`PlanTargets`/`PlanBatch`/`PlanBatchRoots`; inspect and report
  them as needed.
- Read-only target resolution, NFO loading, and per-unit planning may run
  concurrently up to configured `cores`; results are collected in deterministic
  input/unit order. Apply is always serial.
- A `Plan` must not be shared for concurrent `Apply` calls; single-use
  protection rejects a second call.
- Do not reuse a failed plan for a retry; always create a new plan from the
  resulting filesystem state.
- Internal caches are per plan/invocation. There is no persistent application
  database or cross-run identity cache; the only persistent media cache is
  Kodi-compatible NFO `fileinfo.streamdetails`.
