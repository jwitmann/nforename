# nforename

`nforename` is a standalone Go CLI and importable Go library for deterministic
renaming of media files, title folders, and existing season folders using
**existing Kodi-compatible NFO metadata**.

It is a renamer, not a metadata manager or library database: NFO files are the
only persistent source of truth, and nothing is inferred from filenames or
fetched from online providers.

## Key properties

- **No NFO, no rename.** Missing metadata is never guessed from a filename.
- **No second database.** No SQLite, Kodi database, application index, or
  persistent cache; `ffprobe` stream details are stored back in the NFO's Kodi
  `fileinfo.streamdetails`.
- **Explicit operation selection.** `--folder`, `--season`, and `--file` choose
  which levels to rename for single targets, target lists, or batch directories.
- **Dry-run by plan omission.** Normal runs write when `Apply` executes;
  `--dry-run` performs the same reads/probing/planning but writes nothing.
- **Safe planning.** Collisions, case-only aliases, swaps/cycles, unsafe path
  components, ambiguous NFO associations, and changed sources are detected
  before writing; existing unrelated targets are never overwritten.
- **Companions stay with media.** NFO sidecars and configured subtitle/artwork
  suffixes follow media basenames; cleanup never deletes files.
- **Editable NFO preservation.** Stream-details updates use surgical XML edits
  and preserve unrelated XML, comments, attributes, and user/custom data.

Standalone audio is out of scope; audio streams inside video files remain fully
supported.

## Requirements

- Go 1.25 or newer (build from source; standard library only, no CGO)
- `ffprobe` on `PATH` (or configured argv) only when media probing is enabled
- An existing JSON configuration file (default `config/config.json`)

## Quick start

```bash
# Build bin/nforename and check its version
make build
./bin/nforename --version

# Create your runtime configuration from the committed example
cp config/config.json.example config/config.json
$EDITOR config/config.json
```

Preview and run a batch directory scan:

```bash
# Preview: rename folder + season + media file levels
./bin/nforename --dry-run --folder --season --file /path/to/media/library

# Apply the same plan
./bin/nforename --folder --season --file /path/to/media/library
```

Operate on one media unit:

```bash
# Rename only the containing title/show folder
./bin/nforename --folder /path/to/Example/Example.mkv

# Rename only the media file, NFO, and configured companions
./bin/nforename --file /path/to/Example/Example.mkv

# Rename folder + season + file for one episode
./bin/nforename --folder --season --file /path/to/Show/Season\ 1/Example.mkv

# Plan multiple exact targets together as one combined plan
./bin/nforename --file /path/to/A/A.mkv /path/to/B/B.mkv
```

## CLI at a glance

```text
nforename [--config path] [--dry-run] [--batch] [--folder] [--season] [--file] <path>...
nforename --version
```

- One or more positional file-or-directory paths are required.
- All paths directories, or `--batch` → batch scan those roots as one batch.
- All paths files/NFO/basenames → one combined exact-target plan.
- Mixed directories and files → usage error; run separately.
- `--folder`, `--season`, `--file` are boolean operation selectors independent
  of batch mode. With none, configured `batch` defaults apply.
- `--batch` explicitly forces batch mode for directory roots.
- Diagnostics go to stderr; normal operation lists actions on stdout.
- Exit codes: `0` success/no-op/skip-only, `1` item/plan/apply failure, `2`
  usage/configuration error.

See [USER_MANUAL.md](USER_MANUAL.md) for the complete CLI, configuration,
template, cleanup, probing, and file-association reference.

## Library at a glance

The root `nforename` package wraps the internal planners. Planning writes
nothing; call `Apply` to execute.

```go
package main

import (
    "context"
    "fmt"

    "nforename"
)

func main() {
    planner, err := nforename.NewPlanner("config/config.json", nil)
    if err != nil {
        panic(err)
    }

    plan, diagnostics, err := planner.PlanTarget(
        context.Background(),
        "/path/to/Show/Season 1/Example.mkv",
        nforename.Selection{Folder: true, Season: true, File: true},
    )
    if err != nil {
        panic(err)
    }
    for _, diagnostic := range diagnostics {
        fmt.Printf("%s %s: %s\n", diagnostic.Kind, diagnostic.Path, diagnostic.Message)
    }

    // Dry-run: inspect plan.Operations() and skip Apply.
    result, err := plan.Apply()
    fmt.Println(result.Completed, err)
}
```

See [API.md](API.md) for the complete library contract, single-target, multi-target
(`PlanTargets`), batch (`PlanBatch`/`PlanBatchRoots`), custom probers,
diagnostics, and apply semantics.

## Configuration at a glance

Copy `config/config.json.example` to `config/config.json`. The file is strict
JSON: unknown keys, duplicates, nulls, invalid templates/RE2 patterns, invalid
probe settings, duplicate category names/kinds/roots, and relative roots are
errors. A missing selected config is an error for the CLI and library facade.

Topics covered in the user manual:

- `cores` — bounded read-only planning worker count (target resolution and
  NFO/unit planning; defaults to Go parallelism)
- `companion_suffixes`
- `batch` defaults
- `probe` command, refresh policy, timeout, and worker limit
- `categories` with `kind` (`movie`, `tv`, `musicvideo`), roots, extensions,
  templates, and cleanup rules
- NFO association for movies, TV, and music videos
- template expressions, computed aliases, stream shortcuts, and formatting
- cleanup ordering, RE2 replacement expansion, ASCII folding, and safe
  component validation

## Documentation map

- [USER_MANUAL.md](USER_MANUAL.md) — complete user guide for CLI and config
- [API.md](API.md) — Go library API reference and examples
- [CHANGELOG.md](CHANGELOG.md) — generated release history
- [docs/DESIGN.md](docs/DESIGN.md) — canonical behavior contract and design
- [docs/REVIEW-2026-12-19.md](docs/REVIEW-2026-12-19.md) — design-review
  findings and resolution status
- [AGENTS.md](AGENTS.md) — contributor/agent operating rules

## License

MIT — see [LICENSE](LICENSE).

## Development

```bash
make help       # list targets
make build      # build bin/nforename
make test       # all tests with -race
make test-fast  # faster unit-test iteration
make check      # vet + tests + golangci-lint/gocyclo/dupl
make fmt        # gofumpt
make lint-md    # Markdown lint
make clean      # remove bin/
```

Tests use synthetic fixtures in temporary directories, fake probers, and no
network access or real media libraries.

## Releases

`VERSION` is the release version source of truth; `make build` embeds it via
ldflags and `nforename --version` prints it.

- Release tags are annotated `vMAJOR.MINOR.PATCH`.
- The initial release is tagged `v0.1.0` with a seeded changelog section.
- For subsequent releases, run the release helper from a clean tree:

```bash
make release BUMP=patch   # or minor/major; runs check/test/lint-md/build
```

`scripts/release.sh` validates the tree, bumps `VERSION`, prepends the release
section to `CHANGELOG.md`, commits `Release vX.Y.Z`, and creates the annotated
tag locally. It never pushes.

Pushing a `v*` tag triggers `.github/workflows/ci.yml`, which validates the
tree, builds Linux/Darwin/Windows binaries, and creates/updates the GitHub
release using that version's `CHANGELOG.md` section as release notes.

Changelog entries are generated from commit subjects by
`scripts/changelog.sh` (`feat:`, `fix:`, `perf:`, `refactor:`, `docs:`, and
other subjects grouped under Other). `scripts/changelog.sh --backfill`
reconstructs `CHANGELOG.md` from all `v*` tags.
