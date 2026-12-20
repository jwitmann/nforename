# nforename User Manual

This manual describes the complete user-facing behavior of `nforename`: CLI
usage, configuration, metadata association, template rendering, cleanup,
probing, and safe apply semantics.

Canonical internal contract details live in
[docs/DESIGN.md](docs/DESIGN.md); library API details live in [API.md](API.md).

## Contents

1. [Requirements and build](#1-requirements-and-build)
2. [Core model](#2-core-model)
3. [CLI reference](#3-cli-reference)
4. [Examples and workflows](#4-examples-and-workflows)
5. [Configuration reference](#5-configuration-reference)
6. [Template reference](#6-template-reference)
7. [Cleanup and component safety](#7-cleanup-and-component-safety)
8. [NFO association and naming behavior](#8-nfo-association-and-naming-behavior)
9. [Probing and streamdetails cache](#9-probing-and-streamdetails-cache)
10. [Planning, collisions, and apply](#10-planning-collisions-and-apply)
11. [Scope, limits, and troubleshooting](#11-scope-limits-and-troubleshooting)

## 1. Requirements and build

- Go 1.25+ (standard library only, no CGO)
- `ffprobe` available as an executable for media probing; not required when
  `probe.refresh` is `never` or tests inject a fake prober
- An existing strict JSON configuration file

```bash
make build          # build bin/nforename
make test           # unit tests with race detector
make check          # vet, tests, lint suite
make lint-md        # Markdown lint
```

The binary is always built into `bin/`; do not build into the repository root.

## 2. Core model

### 2.1 NFO is the only metadata source

`nforename` never guesses title, year, season, episode, artist, or codec values
from filenames and never contacts online providers. A media file without its
associated mandatory NFO is a skip in batch mode and an error for a direct
target.

NFO files are also the only persistent cache: `ffprobe` results are written into
Kodi's `fileinfo.streamdetails` inside the relevant NFO. There is no database,
library index, hidden cache, or undo database.

### 2.2 Kinds and categories

The NFO root determines the media kind:

| NFO root | Kind | Category behavior |
|---|---|---|
| `<movie>` | `movie` | Movie naming and title-folder behavior |
| `<episodedetails>` | `tv` | Episodic show/anime behavior; uses `tvshow.nfo` in the show folder |
| `<musicvideo>` | `musicvideo` | Exact same-basename music-video behavior |
| `<tvshow>` | metadata only | Not a media unit NFO; rejected as media input |

Supported configured kinds are `movie`, `tv`, and `musicvideo`. The legacy
spelling `show` is accepted as an alias for `tv`. A legacy `audio` kind is
accepted by the loader for compatibility but is inert and selects no workflow;
standalone audio files are out of scope.

Each supported kind may be configured at most once (one category per kind).
Duplicate canonical kinds are configuration errors. A category owns:

- its roots (default library batch scan targets),
- its media-extension allowlist,
- its folder, season, and file templates,
- its cleanup rules for each template output.

Category names are user-defined and unique. The NFO kind selects the single
category for that kind; directory paths are not used to select a category.

### 2.3 Operations

Three boolean operation levels exist:

- `--folder`: rename the containing title folder (movies/MVs) or show folder
  (TV),
- `--season`: rename an existing season folder for episodic media,
- `--file`: rename the media file, its NFO sidecar, and configured companions.

Operation flags are independent of batch mode and are applied as follows:

- **Single target:** the path resolves to one media unit (NFO, media file, or
  basename); selected operations run for that unit only.
- **Batch directory:** the directory is scanned recursively; selected operations
  run for every discovered valid unit.
- With no operation flags, the configured `batch` defaults select the levels.

A selected operation whose template is blank is a no-op. If all selected
operations are no-ops, the command succeeds with a no-action result.

### 2.4 Paths and roots

Any explicit file or directory path is accepted; configured category roots are
not a path gate. The CLI requires one or more positional file-or-directory paths
and processes them as one combined plan. Configured roots remain the default scan
targets for library batch calls with no explicit root.

## 3. CLI reference

```text
nforename [--config path] [--dry-run] [--batch] [--folder] [--season] [--file] <path>...
nforename --version
```

Flags are boolean except `--config`:

| Flag | Meaning |
|---|---|
| `--config path` | Configuration file path (default `config/config.json`) |
| `--dry-run` | Perform reads/probes and print the plan; write nothing |
| `--version` | Print `nforename <version>` and exit without loading config |
| `--batch` | Force batch mode for directory roots (directories already infer batch) |
| `--folder` | Select title/show folder rename operation |
| `--season` | Select existing season-folder rename operation |
| `--file` | Select media file/NFO/companion rename operation |

### 3.1 Path interpretation

One or more positional paths are required.

- **All paths are existing directories** → batch mode scans those roots as one
  batch.
- **No path is a directory** → exact single/multi-target planning for the media
  files, NFO paths, or basenames. Missing paths are target-resolution errors.
- **Mixed directory and file paths** → usage error; run directories and files
  separately.
- **`--batch`** forces batch mode; every positional path must be a directory when
  the batch scanner executes (a file path fails root-directory validation).

Multi-target lists use the same exact resolution forms as single targets: exact
NFO paths, media paths, or basenames (no container-NFO fallback or filename
identity inference). `tvshow.nfo` is rejected as a direct target even in a list.
Multiple selected files from one show/season are grouped into one plan, so the
title/season folder is renamed once and cross-target collisions/swaps are checked
globally. Per-target resolution failures are error diagnostics while valid
independent targets continue; duplicates (including media/NFO/basename aliases
and hardlinks) are processed once in first-seen order. Folder/season operations
rename the whole containing folder, including unselected siblings; use `--file`
when only media/NFO/companions should change.

### 3.2 Output and exit status

- Successful actions are printed to **stdout** (`renamed ...`, `updated NFO ...`,
  or `no actions` in dry-run/no-op mode).
- Diagnostics (skips and errors) are printed to **stderr**.
- Exit codes:
  - `0`: complete run, no-op, or skip-only batch run
  - `1`: item, plan, or apply failure (including a run with isolated errors)
  - `2`: usage or configuration error

For a batch or multi-target list with both valid and invalid units, valid units
are planned/applied and isolated errors still make the final exit status `1`.

### 3.3 Dry-run

`--dry-run` performs the same discovery, resolution, probing, collision
planning, and output formatting as a normal run, but performs no NFO writes and
no filesystem renames. `ffprobe` may still execute according to `probe.refresh`.
Because NFO streamdetails are not saved in dry-run, repeated dry-runs may repeat
probes for NFOs that still lack cached streamdetails.

## 4. Examples and workflows

```bash
# Batch scan one directory; rename folder + season + file levels.
nforename --folder --season --file /mnt/e/tvrip

# Explicit --batch forces batch mode; folder + file only.
nforename --batch --folder --file /mnt/e/movies

# Single episode: rename containing title/show folder only.
nforename --folder "/path/to/Show/Season 1/Episode.mkv"

# Single episode: rename only its existing season folder.
nforename --season "/path/to/Show/Season 1/Episode.mkv"

# Single episode: rename folder + season + file.
nforename --folder --season --file "/path/to/Show/Season 1/Episode.mkv"

# Single media target: rename media/NFO/companions only.
nforename --file /path/to/Example/Example.mkv

# Multiple explicit targets planned together.
nforename --file /path/to/Example/Example.mkv /path/to/Other/Other.mkv

# Multiple directory roots scanned as one batch.
nforename --folder --season --file /mnt/e/tvrip /mnt/e/tvrip-archive

# Use explicit config and preview without writes.
nforename --config /etc/nforename.json --dry-run --file /path/to/Example.mkv
```

## 5. Configuration reference

### 5.1 Loading and strictness

- Default path: `config/config.json`; override with `--config`.
- `config/config.json.example` is the committed example; the real
  `config/config.json` is gitignored.
- The selected configuration file must exist for the CLI and library facade.
  Missing configuration is an error, not an empty successful batch.
- JSON is strict: unknown or case-variant keys, duplicate keys, nulls,
  non-object top-level values, malformed JSON, trailing documents, relative
  roots, duplicate category names/kinds/roots, duplicate extensions within a
  category, invalid RE2 patterns, and invalid probe settings are errors.
- Omitted fields keep their defaults. A low-level library `config.Load` call on
  a missing path returns neutral defaults, but `NewPlanner`/CLI require the
  file to exist.

Defaults:

- `cores`: `runtime.GOMAXPROCS(0)` (available Go parallelism; valid range 1–4096)
- `batch`: `folder`, `season`, and `file` all `true`
- `probe.refresh`: `missing`
- `probe.timeout_seconds`: `60`
- `probe.workers`: `2`
- Default probe command:
  `["ffprobe","-v","error","-show_streams","-show_format","-of","json"]`

### 5.2 Shape

```json
{
  "companion_suffixes": [".srt", ".ass", "-poster.jpg", "-fanart.jpg"],
  "cores": 4,
  "batch": {"folder": true, "season": true, "file": true},
  "probe": {
    "command": ["ffprobe", "-v", "error", "-show_streams", "-show_format", "-of", "json"],
    "refresh": "missing",
    "timeout_seconds": 60,
    "workers": 2
  },
  "categories": [
    {
      "name": "movies",
      "kind": "movie",
      "roots": ["/mnt/e/movies"],
      "media_extensions": [".mkv", ".mp4", ".avi"],
      "templates": {
        "folder": "${movie.title}.${movie.year}",
        "season": "",
        "file": "${folder}.${video.height}.${video.codec}.${audio.codec}"
      },
      "cleanup": {
        "folder": {
          "replace": [{"pattern": "[ _,]", "with": "."}],
          "space_replacement": "",
          "colon_replacement": "-",
          "ascii_folding": false
        },
        "season": {"replace": [], "space_replacement": "", "colon_replacement": "", "ascii_folding": false},
        "file": {
          "replace": [{"pattern": "\\.\\(\\d{4}\\)", "with": ""}],
          "space_replacement": "",
          "colon_replacement": "-",
          "ascii_folding": false
        }
      }
    }
  ]
}
```

### 5.3 Field summary

- `cores`: positive integer (max 4096) bounding concurrent read-only planning
  workers (target resolution, parallel NFO loading, and per-unit planning).
  Defaults to available Go parallelism; omitted values use that default. Probe
  concurrency remains controlled separately by `probe.workers`.
- `companion_suffixes`: string list of configured companion suffixes; matching
  is case-sensitive and additional companions are opt-in.
- `batch`: default operation selection when no operation flags are supplied.
- `probe`: external command argv, refresh policy, per-file timeout, and worker
  concurrency for batch probing.
- `categories`: one category per supported kind:
  - `name` (non-empty, unique),
  - `kind` (`movie`, `tv`, `musicvideo`; `show` legacy alias),
  - `roots` (absolute non-empty paths, unique after cleaning),
  - `media_extensions` (non-empty strings with leading `.`, unique
    case-insensitively per category),
  - `templates` (strings; blank disables that operation),
  - `cleanup` (rules for `folder`, `season`, `file` outputs).

## 6. Template reference

### 6.1 Expressions and paths

Templates are literal text with `${...}` expressions:

```text
${movie.title}
${episodedetails.season, "%02d"}
${tvshow.title, "%.32s"}
${movie.ratings.rating[0].value}
```

- NFO content is addressed with dot paths rooted at `movie`, `tvshow`,
  `episodedetails`, or `musicvideo`.
- Scalar element text is the value.
- Repeated elements require a zero-based index; an unindexed ambiguous
  repeated element is an error.
- Attributes use `@name` as the final segment, e.g.
  `${movie.uniqueid[0].@type}`.
- Missing paths, empty values required by a template, malformed segments, and
  out-of-range indexes are errors. Templates fail closed.

### 6.2 Computed aliases

- `folder`: final title/show folder basename — rendered from the folder template
  and cleaned when the folder template is nonblank; otherwise the existing
  folder basename. Using `folder` inside the folder template is rejected as
  recursive.
- `year`: `movie.year` or `tvshow.year` as applicable.
- `season`, `episode`: numeric values from the current episode NFO.

### 6.3 Stream shortcuts

Stream shortcuts read the current media NFO's `fileinfo.streamdetails`:

- `video`: first video element,
- `audio`: first audio element,
- `subtitle`: first subtitle element,
- indexed forms such as `audio[1]`, `subtitle[2]`.

### 6.4 Formatting

An expression may have one Go-style printf formatter after a comma:

```text
${season, "%02d"}
${title, "%.32s"}
${rating, "%.2f"}
```

- Supported string verbs: `s`, `q`
- Integer verbs: `b`, `c`, `d`, `o`, `O`, `x`, `X`, `U`
- Float verbs: `e`, `E`, `f`, `F`, `g`, `G`
- Literal `%%` is allowed; only one actual directive is allowed.
- Integer values parse as signed `int64`; float values as `float64`; widths and
  precisions are capped at 1024.
- Any Go `fmt` error marker (`%!`) is treated as a template error and never
  persisted into a filename.

## 7. Cleanup and component safety

Cleanup applies independently to rendered folder, season, and file basenames,
in this order:

1. ordered `replace` rules using Go RE2 (`regexp.ReplaceAllString`, supporting
   `$1`, `$2`, `${name}`, and `$$`);
2. `space_replacement` if non-empty;
3. `colon_replacement` if non-empty;
4. best-effort Latin ASCII folding if `ascii_folding` is true.

Rules do not see the media extension or parent directory. Invalid patterns fail
configuration loading. Cleanup never deletes unrelated files or creates
directories.

Every final component is validated: invalid UTF-8, empty names, `.`/`..`,
path separators, NUL, control characters, Windows device names, trailing
Windows spaces/dots, and components longer than 255 bytes are rejected. Final
rename targets are also length-checked before collision validation.

## 8. NFO association and naming behavior

### 8.1 General

- Media/basename resolution and batch discovery look for exact lowercase `.nfo`
  sidecars; an explicitly supplied NFO path is used as given.
- Media extension matching is case-insensitive.
- Directory walks do not follow symlinks.
- A physical file is processed once even if roots overlap, files are hardlinked,
  or aliases of the same explicit target appear in a multi-target list.
- Missing NFO is a batch skip diagnostic and a direct-target error (including
  explicit multi-target lists). Malformed XML or ambiguous associations are
  errors.

### 8.2 Movies

Movie NFO selection order for each media file:

1. exact same-basename `.nfo`;
2. `movie.nfo`;
3. `<current-folder-name>.nfo`.

Exact single/multi-target resolution accepts only the same-basename `.nfo`;
container/folder fallbacks apply only to batch discovery. A container NFO
fallback is valid only for one media file; multiple media sharing one container
NFO are isolated as an error. `movie.nfo` remains fixed when the title folder is
renamed; a folder-named NFO follows the renamed folder; a same-basename movie NFO
follows the media rename.

### 8.3 TV and anime

A show root contains `tvshow.nfo` with root `<tvshow>` supplying show fields
such as `tvshow.title` and `tvshow.year`. Each episode requires an exact
same-basename episode NFO with root `<episodedetails>` supplying episode and
streamdetails data.

- Episode streamdetails are never written into `tvshow.nfo`.
- `tvshow.nfo` is not a media NFO and cannot be targeted as a media unit,
  including inside an explicit multi-target list.
- Episode NFO numbering ambiguity (multiple season/episode values) is rejected.
- A season rename applies only to an existing season directory; all episode
  NFOs in that directory must agree on the season number.
- Loose episodes directly under the show root have no season directory to
  rename; the season operation is a no-op there.

### 8.4 Music videos

Music videos require an exact same-basename `<musicvideo>` NFO per media file.
There is no container/folder NFO fallback and no filename identity inference.
Multiple music videos may share one directory; each media file needs its own
exact sidecar. The NFO and configured companions follow the media basename.

### 8.5 Companion suffixes

NFO sidecars always follow their media. Other companions follow only when
their suffix is listed in `companion_suffixes`:

- `Movie.old.en.srt` with configured `.srt` matches old stem + `.en` + `.srt`;
- `Movie.old-poster.jpg` matches configured `-poster.jpg`;
- unrelated files and prefix lookalikes remain untouched;
- nothing is deleted as unwanted cleanup.

Companion matching is case-sensitive. A non-empty middle token is accepted
only as one dot-prefixed token without additional dots (for example `.en`).
Case-only or dotted basename forms are handled according to the exact NFO and
extension rules above.

## 9. Probing and streamdetails cache

`probe.refresh` controls ffprobe execution:

- `missing`: use existing `fileinfo.streamdetails` when present; probe and
  create it only when absent;
- `always`: probe every selected media unit and replace its streamdetails;
- `never`: never execute a prober; templates requiring missing stream values
  fail for that item.

Probing is selected by the operation plan: file-selected units with nonblank
templates are evaluated, and folder/season templates using stream shortcuts can
require probing even without a file operation. Batch and multi-target probing
uses up to `probe.workers` concurrent workers; each probe has
`probe.timeout_seconds`. The configured `ffprobe` argv is executed directly,
never through a shell.

Mapped fields include uppercase codec names, video width/height, duration
rounded to whole seconds (stream duration with format fallback), display aspect
ratio rounded to two decimals with width/height/sample-aspect fallback, audio
channels/language, subtitle language, and preserved existing stereomode when
available. A missing executable, failed exit, timeout, invalid JSON, or output
larger than the supported limit is an item error and never fabricates data.

## 10. Planning, collisions, and apply

Planning is read-only. Before writing, it resolves all units and validates:

- missing fields and ambiguous NFO associations;
- unsafe generated path components;
- duplicate sources and case-insensitive duplicate targets;
- existing unrelated targets (never overwritten);
- case-only changes, swaps, and cycles (temporary same-parent names are used
  where required);
- parent-directory changes (file renames stay in their existing parent);
- source changes observed after reading/planning.

Read-only target resolution, NFO loading/parsing, and per-unit planning may run
concurrently up to the configured `cores`; multi-target lists share directory
and parsed-NFO caches, and diagnostics/operation collection remain in
deterministic input/unit order. Applying operations is always serial.

Source change checks compare file identity, mode, size, and modification time
for media and other rename sources; NFO updates additionally compare source
content via a SHA-256 digest. Media content hashing is not performed. This
guards against concurrent modification but is not a cross-process transaction
or lock.

Apply ordering within a plan:

1. atomic NFO streamdetails updates (same-directory temp file, permissions
   preserved, source validation before atomic rename);
2. media file, mandatory NFO sidecar, and configured companion renames;
3. existing season-folder renames;
4. title/show folder renames.

Planning and probing honor context cancellation; once Apply starts it runs
synchronously to completion or first error and reports completed operations.
Apply is not rolled back on failure; partial completions are reported and a new
plan should be created from the resulting filesystem state.

## 11. Scope, limits, and troubleshooting

- **Standalone audio files:** out of scope; audio streams inside video remain
  supported.
- **Missing mandatory NFO:** batch skip / direct error. Do not infer metadata
  from filenames.
- **Provider/online data:** never fetched; NFO content is authoritative.
- **No persistent index:** no Kodi/application database is read or created.
- **No deletes/recursive moves/cross-filesystem copies:** operations rename
  existing same-parent entries; directories are not created.
- **No symlink following:** symlinked media, roots, or sidecars are rejected or
  skipped according to operation context.
- **No guaranteed rollback:** inspect partial `Completed`/stderr output and
  plan again from current state after a failure.
- **Probe failures:** check `ffprobe` availability/command, `probe.refresh`,
  timeout, and worker settings; rerun with `--dry-run` to inspect diagnostics
  without writing.
- **Configuration errors:** exact lowercase JSON keys are required; missing
  selected config is an error; copy the committed example as a starting point.
- **Template failures:** missing/ambiguous/empty values and unsafe cleanup
  output fail closed rather than producing guessed names.
- **Collision failures:** inspect reported paths; existing unrelated targets
  and duplicate sources/targets are never overwritten.
- **Dry-run repeats probing:** dry-run does not save streamdetails; repeated
  dry-runs re-probe NFOs that still have no cached streamdetails.
