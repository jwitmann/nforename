# nforename — canonical design

## 1. Product contract and current status

`nforename` is a standalone Go console application and importable library for
renaming media files, title folders, and existing season folders from existing
Kodi-compatible NFO metadata. It replaces the tinyMediaManager renaming
capability without requiring tinyMediaManager, a license, Java, a Kodi
installation, or any metadata database.

The non-negotiable rules are:

1. **NFO is mandatory truth.** No NFO means no rename. The tool never invents
   titles, years, season numbers, episode numbers, or media information.
2. **No database.** NFO files are the only persistent metadata store. There is
   no SQLite/Kodi database, persistent index, hidden cache, or provider lookup.
3. **Configuration drives behavior.** Roots, extensions, category templates,
   cleanup, companion suffixes, probe settings, and default batch operations
   live in JSON. Blank templates disable their operation.
4. **Normal execution writes; `--dry-run` does not.** Dry-run may read media
   and execute ffprobe to construct an accurate plan, but writes no NFO and
   renames nothing.
5. **Deterministic planning precedes writes.** Missing values, malformed NFO,
   ambiguous associations, unsafe path components, and collisions are visible
   errors/skips, never invitations to guess.
6. **Kodi-compatible edits preserve user data.** Stream details use Kodi's
   `fileinfo.streamdetails`; unrelated XML, TMM extensions, custom extensions,
   comments, watched state, and identifiers remain intact.

**Current status: Step 5 music-video file workflow.** The repository supports
direct and batch movie/TV workflows, movie/TV folder operations, and
file-focused music-video renaming with exact sidecars and companions.
Category-owned extensions, probing, collision isolation, and dry-run are shared.
The root `nforename` package exposes that surface to library callers as
`Planner.PlanDirect`/`PlanBatch` returning an applyable `Plan`.
Standalone audio is out of scope; audio streams inside video media remain
supported. Full revised-scope acceptance still requires final verification and
read-only smoke evidence.

**Path and kind model (implemented 2026-12-19):** nforename is a renamer, not
a library manager. Kind comes from the mandatory NFO (`movie`/`tv`/`mv`); `tv`
covers all episodics (TV and anime alike). Any explicit direct or batch path is
accepted — configured roots are **not** a gate. The CLI requires one or more
positional paths (all directories or all exact targets); configured roots remain
default library batch scan targets when a root is omitted. Category selection is
by kind (one configured category per kind), and containment is bounded by the
explicit input/root path rather than a configured library root.

## 2. Reference behavior without runtime coupling

tinyMediaManager is the functional reference for independent folder, season,
and filename patterns; blank patterns disabling work; media-info tokens;
companion handling; and character replacement. It is not a runtime dependency.
The project exists because the user is moving away from TMM and its licensing.

Other media managers provide overlapping behavior, but their database/UI/
provider model is not this tool's architecture. In particular, filename parsers
and online matchers are not fallbacks for missing NFO data. Source reuse from
another project requires a separate license and design review; no such reuse is
assumed here.

Official format references:

- Kodi episodes: <https://kodi.wiki/view/NFO_files/Episodes>
- Kodi movies: <https://kodi.wiki/view/NFO_files/Movies>
- Kodi TV shows: <https://kodi.wiki/view/NFO_files/TV_shows>
- TMM movie renamer: <https://www.tinymediamanager.org/docs/movies/renamer>
- TMM TV renamer: <https://www.tinymediamanager.org/docs/tvshows/renamer>

Kodi explicitly supports movie and episode `fileinfo.streamdetails`, including
multiple audio and subtitle entries. Since Kodi v18, playback no longer
overwrites those imported values. The NFO cache is therefore intentional and
Kodi-compatible, not a replacement private database.

## 3. Architecture

The CLI is a thin argument/config/output adapter, and the root `nforename`
package is the library composition facade. Both sit over the leaf public
contracts in `renamer` (plan, selection, diagnostic, prober, and apply-result
types) and the internal planners. Implementation helpers remain separated by
concern:

| Area | Responsibility |
|---|---|
| `renamer` | Leaf public plan/selection/diagnostic/prober contracts |
| root `nforename` facade | Library `Planner` composition over internal planners |
| `internal/config` | Strict JSON loading and structural validation |
| NFO XML helper | Generic XML tree read and surgical streamdetails update |
| Discovery helper | Config-root, title, season, media, and NFO association |
| Template helper | Field paths, aliases, indexing, printf-like formatting |
| Cleanup helper | Ordered RE2 replacements and generic replacements |
| Probe helper | ffprobe process execution and JSON-to-streamdetails mapping |
| Plan/apply helper | Companion plans, collision graph, safe ordered execution |

The initial Go module uses the standard library and no CGO. `ffprobe` is an
external executable invoked directly with an argv array, never through a
shell. Unit tests inject a fake prober. No network access is needed by the
product.

## 4. Configuration

### 4.1 Loading

Default path: `config/config.json`. Override with `--config <path>`.
`config/config.json` is gitignored; `config/config.json.example` is the
committed, working example.

A missing file yields neutral defaults from the low-level `config.Load` API:
no roots, media extensions, categories, or active templates. It is not created
automatically. The library facade `NewPlanner` and CLI require the selected
configuration file to exist and report an error instead of running an empty
batch. Unknown or case-variant
JSON keys, duplicate JSON keys, null values, non-object top-level values,
malformed JSON, trailing JSON documents, invalid RE2 patterns, duplicate
extensions/category names/category kinds/roots, relative roots, and invalid probe settings
are errors. Omitted fields retain defaults.

Default batch selection is folder + season + file. Default probe policy is
`missing`, with a 60-second per-file timeout and two probe workers. `cores`
defaults to `runtime.GOMAXPROCS(0)` (valid `1..4096`) and bounds read-only
planning workers. Example paths are examples only; code contains no hardcoded
library roots.

### 4.2 Shape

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
      "roots": ["/mnt/e/movies", "/mnt/e/archive/MOVIES"],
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

`cores` bounds concurrent read-only planning work (parallel NFO parsing and
per-unit planning); it defaults to `runtime.GOMAXPROCS(0)` and is validated in
`1..4096`. Probe concurrency remains separately bounded by `probe.workers`.

Category names are user-defined and unique, and each supported kind may be
configured at most once (one category per kind). `kind` selects behavior. Kind
is read from the mandatory NFO and selects the single category configured for
that kind. Supported kinds:

- `movie`: movie sidecar/container NFO and title-folder semantics;
- `tv`: episodics — TV and anime alike; `tvshow.nfo` plus episode sidecars
  (legacy config kind `show` is accepted as an alias for `tv`);
- `musicvideo`: same-basename music-video NFO, without a Kodi database.

The example uses one `tv` category covering both TV and anime roots; anime is
not a separate behavioral kind.

Configured roots are default scan targets for bare `--batch`, not a registry of
libraries the tool is limited to. Any explicit path is valid input; a path
outside configured roots is not an error. Each category owns its
`media_extensions` allowlist; there is no shared top-level list, and resolution
uses the selected kind category's extensions. No old PHP tooling or Kodi music
database is read.

Standalone audio is deliberately out of scope: audio libraries are driven by
playlists and embedded tags, which dedicated tag tools handle better than an
NFO renamer. The legacy `audio` kind value remains accepted by the loader for
compatibility, but it selects no workflow and is not a supported category kind.
Audio streams inside video media remain fully supported.

### 4.3 Companion suffixes

A movie/episode sidecar NFO is always associated with its media and follows a
media basename rename, regardless of whether `.nfo` appears in the configurable
companion list. Other companions are opt-in by suffix:

- `Movie.old.en.srt` matches old basename + `.en` + configured `.srt` and
  becomes `Movie.new.en.srt`;
- `Movie.old-poster.jpg` matches configured `-poster.jpg` directly;
- unrelated files and prefix lookalikes are untouched;
- no file is deleted or treated as unwanted cleanup.

Companion prefix and suffix matching is case-sensitive. A non-empty middle
token is accepted only as one `.`-prefixed token with no additional dots
(for example `.en` in `Movie.old.en.srt`); multi-token middles such as
`Movie.old.en.forced.srt` are not matched unless a longer configured suffix
covers them.

The original media extension is preserved. Templates generate the basename,
not the extension.

## 5. Discovery and NFO association

### 5.1 Common rules

Media extension matching is case-insensitive. Directory walks do not follow
symlinks. A physical file is processed once even if roots overlap. Missing NFO
is a skip with a path diagnostic in batch mode and an error in direct mode.
Malformed XML or multiple equally valid associations is an error, never a
reason to parse the filename for identity or numbering.

Media/basename resolution and batch discovery expect the exact lowercase `.nfo`
sidecar name; an explicitly supplied NFO path is used as given.

Every template value comes from the associated NFO context or a documented
computed alias. The existing filename is input for locating a same-basename
sidecar, not a source of title/year/season/episode metadata.

### 5.2 Movies

For each media file, NFO selection order is:

1. exact same-basename `.nfo`;
2. conventional container `movie.nfo`;
3. conventional `<current-folder-name>.nfo`.

A container NFO fallback is valid only when exactly one media file uses it.
If several media files share one container NFO, per-file streamdetails and
companion writes would be ambiguous; those files are skipped with a diagnostic.
Separate same-basename NFOs make multi-file folders deterministic.

The movie root is `<movie>`. `movie.nfo` remains fixed when the folder is
renamed. A folder-named NFO follows a folder rename so it remains
`<new-folder-name>.nfo`; a same-basename movie NFO follows the media rename.

### 5.3 TV and anime

A show root has `tvshow.nfo` with root `<tvshow>`. It supplies show fields such
as `tvshow.title` and `tvshow.year`. Each media episode requires an exact
same-basename episode NFO with root `<episodedetails>`; it supplies episode
fields and its own `fileinfo.streamdetails`.

Episode streamdetails are **not** written into `tvshow.nfo`. Show metadata alone
never authorizes an episode rename. No SxxEyy filename parsing is used to fill
missing episode NFO values.

The initial engine supports one episode details context per media file. Legacy
multi-episode NFO stacks/files are skipped with an explicit unsupported/
ambiguous diagnostic rather than renaming only from the first episode.

A season operation renames an existing season directory only. If episodes are
directly under the show root, there is no season directory to rename and the
season operation is a no-op. The tool does not create a season layout or move
loose episodes into one. All episode NFOs associated with a season directory
must agree on its season number.

### 5.4 Direct/single-target resolution

One or more positional NFO/media/basename paths target media units; configured
roots are not a gate. Each input uses the exact resolution forms below and the
NFO supplies the kind, which selects the category's templates/extensions.

Accepted forms:

- an NFO path: use that exact NFO and find exactly one same-basename media file
  with a configured extension;
- a media path: use that exact file and its same-basename NFO;
- a basename without extension, or a dotted basename whose `<path>.nfo` exists:
  resolve that NFO and exactly one configured media extension.

Zero or multiple media matches are errors. A direct `tvshow.nfo` has no
same-basename media and is rejected with guidance to use batch mode on the show
root, including when it appears in a multi-target list. The same selected
`--folder`, `--season`, and `--file` operations apply to each target unit as in
batch mode: title/show folder, existing season folder (if any), and media/NFO/
configured companions respectively.

Multiple exact targets are planned together as one combined plan, reusing the
batch grouping, probe, and collision pipeline. Targets from one show/season share
one title/season rename; cross-target collisions/swaps isolate every involved
unit; folder/season renames still move all containing-folder siblings. Per-target
resolution failures are `error` diagnostics while independent valid targets
continue; duplicate inputs (including media/NFO/basename aliases and hardlinks)
resolve once in first-seen order. Exact target resolution does not use batch
container-NFO fallbacks or directory walking. Multiple directory roots scan as
one batch; mixing directories and files in one invocation is a usage error.

### 5.5 Music videos

Music videos use an exact same-basename `<musicvideo>` NFO in direct and batch
modes. Each NFO has exactly one associated media file; there is no container-NFO
fallback or filename-based identity inference. Multiple music videos may share
a directory because they normally have no artwork/banner sidecar set; each file
still requires its own exact same-basename NFO. The sidecar and configured
companions follow the media basename. Generic `musicvideo` fields and the normal
probe/streamdetails pipeline are supported.

The initial MV workflow renames files and companions only. Folder and season
operations are unsupported; their category templates must be blank. Existing
parent directories, including decade and release folders, are never renamed by
the MV workflow.

## 6. ffprobe and the NFO stream-details cache

### 6.1 Execution and reuse

The configured argv is executed directly with the media path appended. The
expected command is equivalent to:

```bash
ffprobe -v error -show_streams -show_format -of json MEDIA_FILE
```

`probe.refresh` has three deterministic values:

- `missing`: trust an existing `fileinfo.streamdetails` element; probe and
  create it only when absent;
- `always`: probe every selected media file and replace its stream details;
- `never`: never execute a prober; templates requiring unavailable stream
  fields fail for that item.

Existing streamdetails are user/NFO truth under `missing`; the tool does not
second-guess partial entries or repeatedly probe files that legitimately have
no subtitle/audio stream. Probes may run concurrently up to `probe.workers`.
Each has a context timeout. Apply is serialized even when probing is parallel.

Dry-run performs the same reads/probes and reports a pending NFO update, but
does not save it. A missing executable, timeout, invalid JSON, or failed probe
is an item error and never produces fabricated stream details.

### 6.2 Kodi mapping

The selected primary video stream is the first non-attached-picture video
stream. Audio/subtitle entries retain ffprobe stream order. External subtitles
are not inferred from filenames.

| NFO field | Probe source/rule |
|---|---|
| `video.codec` | Uppercase `codec_name` (for example `hevc` → `HEVC`) |
| `video.aspect` | Display aspect ratio as decimal, rounded to two places with trailing zeros trimmed |
| `video.width` | Stream width |
| `video.height` | Stream height |
| `video.durationinseconds` | Stream duration, format duration fallback, rounded to nearest second |
| `video.stereomode` | Existing value preserved where possible; otherwise empty, never guessed |
| `audio.codec` | Uppercase `codec_name` |
| `audio.language` | Existing stream language tag, preserved without translation |
| `audio.channels` | Stream channel count |
| `subtitle.language` | Existing stream language tag, preserved without translation |

If display aspect ratio is absent, it may be calculated from width, height,
and sample aspect ratio; this is arithmetic, not metadata identification. An
unavailable value remains empty and any template referencing it fails clearly.

A probe update inserts or replaces only the streamdetails collection under the
current movie/episode/music-video NFO root. Other `fileinfo` fields and
all unrelated XML remain. The XML representation preserves unknown elements,
attributes, processing instructions, and comments rather than round-tripping
through a lossy fixed struct.

NFO writes use a same-directory temporary file, preserve permissions, check
that the source did not change after planning, flush/close successfully, and
atomically replace the original. Logs report paths/actions, never NFO content.

## 7. Template engine

### 7.1 Expressions

Normalized expression forms are:

```text
${movie.title}
${episodedetails.season, "%02d"}
${tvshow.title, "%.32s"}
${movie.ratings.rating[0].value}
```

The user-facing dot path addresses NFO XML as JSON-like content. Root contexts
are `movie`, `tvshow`, `episodedetails`, and `musicvideo`. Scalar element text
is the value. Repeated elements require a
zero-based index unless a documented shortcut says otherwise. Attributes are
addressed with `@name` (for example `movie.uniqueid[0].@type`). Missing paths,
out-of-range indexes, ambiguous unindexed repeated values, and empty values
used by a template are errors.

Stream shortcuts address the current media NFO's
`fileinfo.streamdetails` directly. Repeated XML elements are represented as an
ordered array internally, not as an object with duplicate keys:

- `video` = first `video` element;
- `audio` = first `audio` element;
- `subtitle` = first `subtitle` element;
- `audio[1]`, `subtitle[2]`, and similar indexes select later streams.

Computed aliases are:

- `folder`: final folder basename — the rendered folder template after folder
  cleanup when nonblank, otherwise the existing title-folder basename; using
  `folder` inside the folder template is rejected as recursive;
- `year`: `movie.year` or `tvshow.year` as appropriate;
- `season` and `episode`: current episode NFO's numeric values.

The default-like TV/anime filename is therefore:

```text
${folder}.S${season, "%02d"}.E${episode, "%02d"}.${video.height}.${video.codec}.${audio.codec}
```

### 7.2 Formatting

With no formatter, scalar text is emitted unchanged. A formatter contains one
Go printf directive, with `%%` permitted as a literal percent. Integer verbs
parse a signed `int64`; floating verbs parse `float64`; string verbs use the
original text. Width, precision, flags, overflow, and incompatible verb/value
combinations are validated. Formatting uses Go `fmt.Sprintf`; any `%!` error
marker is treated as a template error rather than written into a filename.

Examples: `%02d`, `%5s`, `%.5s`, and `%.2f`.

## 8. Cleanup and safe path components

Cleanup applies independently to the rendered folder, season, and file
basename. Rules are ordered:

1. each `replace` rule in listed order;
2. optional space replacement when `space_replacement` is non-empty;
3. optional colon replacement when `colon_replacement` is non-empty;
4. optional best-effort ASCII folding.

Each replacement object is the JSON equivalent of `$replace(pattern, with)`:

```json
{"pattern": "(1080p|2160p)\\.(HEVC|AVC)", "with": "$1.$2"}
```

Patterns use Go's RE2-compatible `regexp` engine. Applying a rule means
`regexp.ReplaceAllString`: `$1`, `$2`, `${name}`, and `$$` have Go's standard
expansion behavior. Invalid patterns fail config loading. Rules do not see the
media extension or parent path.

ASCII folding is deterministic and best-effort: common Latin accents fold to
base letters and explicit multi-character equivalents handle cases such as
`Ä → Ae` and `ß → ss`; unmapped non-ASCII characters remain unchanged. This
avoids silently deleting Japanese or other titles.

After cleanup, a result must be a single non-empty path component. Empty names,
`.`, `..`, NUL, `/`, `\\`, platform-reserved device names, trailing Windows
spaces/dots, control characters, and components longer than 255 bytes are
rejected. Cleanup is not permission to create directories, traverse upward, or
relocate outside the current parent. Final rename targets are also length-checked
before collision validation.
Characters illegal for the actual target filesystem but not covered by config
cause a visible error; the tool does not silently invent another title.

## 9. CLI contract

```text
nforename [--config path] [--dry-run] [--batch] [--folder] [--season] [--file] <path>...
nforename --version
```

`--version` prints `nforename <version>` and exits 0 without loading
configuration. The build embeds the repository `VERSION` file through ldflags;
unversioned development builds print `dev`.

One or more positional file-or-directory paths are required. All flags are
booleans and independent of the positional paths:

- all positional paths are existing directories, or `--batch` is given: batch
  scan those roots as one batch (`--batch` with a file fails root-directory
  validation);
- no positional path is a directory: exact single/multi-target planning for the
  file, NFO, or basename paths;
- mixed directory and file paths: usage error, run them separately;
- `--folder`, `--season`, and `--file` select which levels to rename: title/show
  folder, existing season folder (if any), and media file (plus mandatory/
  configured NFO/companions);
- with no operation flags, configured `batch` defaults select the levels.

The same operation selectors apply in single-target, multi-target, and batch
modes. A selected operation whose category template is blank is a no-op. If
every selected template is blank, the command succeeds with a no-action summary.

Examples:

```bash
# Batch-scan one directory; rename folder + season + file levels.
nforename --folder --season --file /mnt/e/tvrip

# Batch folder + file only; season disabled even if its template is nonblank.
nforename --batch --folder --file /mnt/e/movies

# Multiple directory roots scanned as one batch.
nforename --folder --season --file /mnt/e/movies /mnt/e/movies-archive

# Single media target: rename only the containing title/show folder.
nforename --folder /mnt/e/movies/Example/Example.mkv

# Single media target: rename only the media file/NFO/companions.
nforename --file /mnt/e/movies/Example/Example.mkv

# Multiple exact targets planned together.
nforename --file /mnt/e/movies/A/A.mkv /mnt/e/movies/B/B.mkv

# Preview direct target list without writes.
nforename --dry-run --file /mnt/e/movies/A/A /mnt/e/movies/B/B.mkv
```

Batch roots are scanned directly, with containment bounded by each root.
Category selection is by kind from the mandatory NFO; configured roots are scan
targets, not category gates. Single/multi-target planning uses each resolved
media's folder/season context and never scans sibling units. Exact targets use
the direct resolution forms and reject `tvshow.nfo`; shared show/season targets
still share one folder rename and cross-target collisions are global.

Usage/config errors exit 2. Successful complete/no-op runs exit 0. A batch run
containing only skip diagnostics also exits 0; stdout reports `no actions` and
stderr lists the skipped paths. A run with any item/plan/apply error exits 1
after reporting independent successful items. Output lists NFO updates,
renames, skips, and errors with old/new paths; it never dumps metadata or
credentials.

## 10. Planning, collisions, and apply

Planning builds media-unit operations before writing. Invalid units are
excluded with diagnostics; unrelated valid units may proceed. Cross-unit
collisions exclude every involved unit. Exit status remains nonzero if any
selected unit failed. Read-only target resolution, NFO loading, and per-unit
planning may run concurrently up to configured `cores`; target lists share
directory and parsed-NFO caches, results are collected in deterministic input/
unit order, and apply remains serial.

The plan includes every NFO update, media rename, mandatory NFO sidecar rename,
configured companion rename, season-folder rename, and title-folder rename.
It detects:

- two sources targeting one path;
- an existing unrelated target (never overwritten);
- case-only changes and case-insensitive aliases;
- rename swaps/cycles, which require unique same-parent temporary names;
- sources or targets escaping their allowed parent/root;
- source changes between planning and apply.

A run assumes that other processes are not modifying the involved library paths.
Do not populate or edit the same paths during a run. Planning/apply checks detect
changes observed before a rename, but they are not cross-process locks and do not
make a simultaneous third-party filesystem mutation transactional. Media and
other rename-source change detection compares file identity, mode, size, and
modification time; NFO updates additionally compare source content via SHA-256
digest. Media content hashing is not performed.

Planning and probing honor context cancellation. Once Apply begins it runs
synchronously to completion or first error, reports completed operations, and
does not abort halfway through a multi-file plan.

Execution order within a title is:

1. atomically update old-path NFOs required for probe caching;
2. rename media and all sidecar/companions;
3. rename existing season folders;
4. rename the movie/show folder last.

All renames stay on the same filesystem and within the existing parent for
file/season/folder component changes. No directory creation, recursive move,
cross-filesystem copy, or cleanup deletion is implied. A filesystem failure is
reported with completed operations listed; the tool does not claim global
transactionality or write a persistent undo database.

## 11. Testing and implementation phases

All tests use synthetic NFO/media trees in `t.TempDir()`. Real `/mnt` libraries
are read-only research inputs and are never apply-mode test targets. Real NFOs
are not copied into fixtures because they can contain private/provider URL
material. Tests never require ffprobe; a fake returns controlled JSON. Race,
collision, dry-run, and failure-path tests are mandatory.

### Step 0 — bootstrap (committed)

- Go module and CLI help that explicitly rejects execution as unimplemented.
- Strict config loader/defaults/validation and example drift tests.
- Canonical docs, Makefile, private VCC Brain, VCC compaction, and local
  dev-framework configuration.

### Step 1 — lossless-enough NFO and rendering primitives (committed)

- Generic XML parsing and surgical atomic streamdetails replacement.
- Field resolver, aliases/indexes, formatter validation, and RE2/generic cleanup.
- Fail-before/pass-after tests for unknown XML preservation, computed folder/year
  rendering without duplicated components, numeric/string
  formatting, `$1`/`${name}` replacement, and unsafe component rejection.

### Step 2 — media probing (committed)

- ffprobe-compatible process adapter, timeouts, fake-prober fixtures, and all
  stream mappings.
- `missing`/`always`/`never` behavior and dry-run NFO no-write proof.

### Step 3 — direct file workflow (committed)

- NFO/media/basename resolution and movie/episode file rename planning/apply.
- Mandatory NFO and configured companion handling, collision/swap/case tests.

### Step 4 — batch and folder workflows (committed)

- Config-root discovery, operation overrides, blank-template behavior,
  title-folder and existing-season-folder renaming.
- Missing/ambiguous NFO isolation, overlapping roots, cross-unit collisions,
  changed-since-read protection, and dry-run equivalence.

### Step 5 — music video and release hardening (committed)

- Music-video NFO fixtures with no Kodi/old-PHP database dependency.
- Full `make test` race pass, `make check`, Markdown lint, peer review, and
  read-only dry-run smoke tests against explicitly selected sample subtrees.

### Product acceptance

The contract is fulfilled only when direct and batch movie, TV, anime, and
music-video file workflows pass end-to-end tests; blank templates and CLI
selections match §9;
NFO-only/no-guess behavior is proven; probe results round-trip into preserved
Kodi NFO; companions remain associated; dry-run writes nothing; apply performs
exactly the validated plan; and the full verification/review matrix passes.
