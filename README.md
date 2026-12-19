# rename-tool

`rename-tool` is a standalone Go CLI and importable Go library that renames
media files, title folders, and existing season folders from **existing Kodi-
compatible NFO files**. It replaces tinyMediaManager's rename capability without
TMM, Java, a license, a Kodi database, or any other metadata database.

> **Status: Step 5 music-video file workflow.** The CLI supports direct and
> batch movie/TV renaming, movie/TV folder operations, and exact
> sidecar-based music-video file/companion renaming. Category extensions,
> probing, dry-run, and collision isolation are shared. Standalone audio is out
> of scope; audio streams in video remain supported. See
> [docs/DESIGN.md](docs/DESIGN.md) for the full contract and
> implementation phases.

## Settled behavior

- **No NFO, no rename.** Titles, years, and episode numbers are never guessed
  from filenames or fetched from a provider.
- **NFO is the only store.** No SQLite/Kodi database or persistent index.
- **Independent templates.** Folder, season, and file templates are separately
  configurable; a blank template disables that operation.
- **Batch and direct modes.** Batch scans configured roots by default or any
  explicit path; direct mode accepts an NFO, media path, or basename anywhere.
- **Immediate writes by default.** `--dry-run` performs all reads/planning and
  any needed ffprobe calls, but writes no NFOs and renames nothing.
- **ffprobe media info.** Stream details are cached in Kodi's
  `fileinfo.streamdetails`, not in an application database.
- **Generic NFO templates.** Dot paths, zero-based stream/repeated-element
  indexes, and printf-like formatting such as `%02d` and `%.32s`.
- **Go RE2 cleanup.** Ordered replacements support `$1`, `$2`, `${name}`, and
  `$$`, plus optional space, colon, and ASCII-folding passes.
- **Companions stay together.** Movie/episode/music-video NFOs follow media;
  additional subtitle/artwork suffixes are configurable. Nothing is deleted as
  cleanup.
- **Plan safety.** Missing fields, ambiguity, unsafe path components, source
  changes, and collisions produce errors rather than overwrites or guesses.

## Command shape

```bash
# Batch-scan one directory; rename folder + season + file levels.
rename-tool --folder --season --file /mnt/e/tvrip

# Explicit --batch forces batch mode; folder + file only.
rename-tool --batch --folder --file /mnt/e/movies

# Single media target: rename only the containing title/show folder.
rename-tool --folder /path/to/Example/Example.mkv

# Single media target: rename only the media file/NFO/companions.
rename-tool --file /path/to/Example/Example.mkv

# Direct NFO, media, or extensionless basename; preview without writes.
rename-tool --dry-run --file /path/to/Example.nfo
rename-tool --dry-run --file /path/to/Example.mkv
rename-tool --dry-run --file /path/to/Example
```

Exactly one positional file-or-directory path is required. A directory selects
batch scanning; a file, NFO, or basename selects one single media unit.
`--folder`, `--season`, and `--file` are boolean operation selectors
independent of batch mode; with none, configured `batch` defaults apply. The
same selected operations run for a single target or for every unit in a batch.
`--batch` forces batch mode explicitly.

Any explicit single-target or batch path is accepted — configured roots are not
a gate (they remain library batch defaults when no root is supplied). Kind is
read from the mandatory NFO: `movie`, `tv` (all episodics, TV and anime alike),
or `mv`; it selects the single configured category for that kind.

Skips and errors go to stderr. Complete, no-op, and skip-only batch runs exit 0
(skip-only output reports `no actions`); item/plan/apply errors exit 1; usage
and configuration errors exit 2.

## Library usage

The root `renametool` package wraps the internal planners. Planning writes
nothing; call `Apply` to execute (skip it for a dry run):

```go
planner, err := renametool.NewPlanner("config/config.json", nil)
plan, err := planner.PlanDirect(ctx, "/path/to/movie.mkv")
result, err := plan.Apply()
```

Pass a custom `renamer.Prober` instead of `nil` to supply probing yourself;
otherwise the configured ffprobe command is used (unless probe refresh is
`never`, in which case no prober is built).

`plan.Operations()` returns a copy of the planned actions for inspection.
`Apply` is single-use, even after a partial failure; create a new plan to retry.

For batch use `planner.PlanBatch(ctx, root, selection)`; `planner.BatchDefaults()`
returns the configured default selection, and a zero `Selection` runs no
operations. `planner.PlanTarget(ctx, input, selection)` applies the same
selected folder/season/file operations to one NFO/media/basename target;
`PlanDirect` remains the file-operation-only shorthand.

## Configuration

Copy the committed example, then edit the real gitignored file:

```bash
cp config/config.json.example config/config.json
```

The selected configuration file must exist; a missing file is a usage/load
error rather than a silent empty batch.

The example declares movies, TV (including anime), and music videos with their
actual example roots and templates. Each category owns its `media_extensions` allowlist; there
is no shared top-level extension list. Music-video categories support exact
sidecar-based file/companion renaming without a Kodi music database. Standalone
audio is out of scope because playlists and embedded tags are handled better by
dedicated tag tools.

A typical show filename template is:

```text
${folder}.S${season, "%02d"}.E${episode, "%02d"}.${video.height}.${video.codec}.${audio.codec}
```

A cleanup rule is JSON rather than nested function-string quoting:

```json
{"pattern": "(1080p|2160p)\\.(HEVC|AVC)", "with": "$1.$2"}
```

`ffprobe` must be installed and discoverable before real probing. Its executable
and arguments are configurable as an argv array. It is not needed for unit
tests, which use fake probe output.

## Development

```bash
make help       # list targets
make build      # build bin/rename-tool
make test       # all tests with -race
make test-fast  # faster unit-test iteration
make check      # vet + tests + golangci-lint/gocyclo/dupl
make lint-md    # Markdown lint
make clean      # remove bin/
```

Agent rules and invariants live in [AGENTS.md](AGENTS.md). The authoritative
NFO association, template, probing, CLI, collision, and acceptance contracts
live in [docs/DESIGN.md](docs/DESIGN.md).
