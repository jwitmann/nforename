# AGENTS.md — nforename

Context and working rules for agents. `docs/DESIGN.md` is authoritative for
product behavior; this file distills rules that must not be broken.

Status: **Step 5 music-video file workflow**. The CLI supports direct single and
multi-target lists, configured and multi-root batch movie/show workflows,
movie/show folder operations, and exact sidecar-based music-video
file/companion renaming. Category extensions, probing, dry-run, and collision
isolation are shared. Standalone audio is out of scope; audio streams inside
video media remain supported.
Do not claim full revised-scope acceptance until final verification and smoke
checks pass.

---

## Tech stack

| Layer | Choice | Rationale |
|---|---|---|
| Language | Go 1.25 | Single native CLI; thin adapter over importable core |
| Dependencies | Go standard library initially; no CGO | Portable, small, auditable |
| Metadata store | Existing NFO files only | No application/Kodi database or persistent index |
| Media probe | External configurable `ffprobe` argv | Broad container/codec support; JSON parsed by Go |
| Config | Strict JSON | Roots/templates/extensions/cleanup/probe are user-owned |
| CLI output | Actions, skips, diagnostics, summaries | Scriptable console workflow; no NFO content dumps |
| Binary | `bin/nforename` | Never build into repository root |

TMM is a functional reference only. Do not add a TMM/Java/license/runtime
dependency. Do not add online matching, filename-based identity inference, or a
Kodi database fallback.

---

## Critical rules

- **No NFO, no rename.** Never guess title, year, season, episode, or media
  information. Missing NFO is a batch skip/direct error.
- **Normal execution writes immediately.** `--dry-run` writes
  neither NFO nor names, although it may execute the read-only prober. Do not
  invert this decision or require `--apply`.
- **No persistent second truth.** No SQLite, Kodi DB, hidden cache, undo DB,
  or persistent library index. Streamdetails are cached in the NFO itself.
- **Movie/episode association is deterministic.** Movies use same-basename NFO
  before `movie.nfo`/folder-NFO fallback; container fallback shared by multiple
  media is ambiguous. Shows use `tvshow.nfo` for show fields and exact episode
  sidecars for episode/stream fields. Never put episode streamdetails in
  `tvshow.nfo` or derive missing numbering from filenames.
- **Blank templates disable work.** CLI operation flags select levels; config
  supplies defaults only when no flags are present. A blank selected template
  is a no-op, not an error or a built-in naming convention.
- **Direct mode is exact.** Accept NFO/media/basename, require exactly one
  associated media file, and perform file/companion operations. Folder/season
  operations belong to batch mode.
- **NFO sidecars follow media.** Additional companions only follow configured
  suffixes. Never delete "unwanted" files or silently overwrite targets.
- **Plan before writing.** Reject missing values, ambiguity, invalid templates,
  unsafe path components, collisions, and changed-since-read sources. Detect
  case-only names and swaps/cycles; never overwrite an unrelated target.
- **Preserve NFO content.** Update only `fileinfo.streamdetails` when probing;
  retain unknown XML, TMM/custom extensions, comments, attributes, user state,
  and IDs. Use atomic same-directory replacement and preserve file modes.
- **Templates fail closed.** Generic dot paths/indexes and computed aliases are
  defined in DESIGN. Stream shortcuts select the first stream unless indexed.
  Missing/empty/ambiguous values and fmt error markers are item errors.
- **RE2 means Go regexp semantics.** Ordered JSON replacement rules use
  `ReplaceAllString`, including `$1`, `$2`, `${name}`, and `$$`. Cleanup cannot
  produce path separators, traversal, empty names, or reserved components.
- **ffprobe is direct execution, never a shell.** Respect timeout/worker config;
  fake it in tests. Existing streamdetails are trusted under `missing` policy.
- **Real libraries are read-only in development.** Never run apply-mode against
  `/mnt` or other real media. Tests use synthetic fixtures in `t.TempDir()`.
- **Never expose secrets.** Do not dump real NFOs/config or credentials embedded
  in provider URLs. Inspect only needed fields with sensitive values excluded.
  Logs contain paths/actions/diagnostics, not NFO contents.
- **Binaries only in `bin/`; anchored `.gitignore` root patterns.** Use explicit
  `int64`/`float64` for persisted/serialized/cross-package values.
- **Config changes and new dependencies require explicit approval.** Keep the
  initial module standard-library-only.

---

## Development commands

Go tools live in `~/go/bin`; use `export PATH="$HOME/go/bin:$PATH"` when needed.
Makefile wrappers are canonical and mirrored in `.dev-framework.yml`:

```bash
make build      # compile bin/nforename
make test-fast  # unit tests, no race detector
make test       # unit tests with -race
make vet        # go vet
make check      # vet + test-fast + full Go lint suite
make lint       # golangci-lint + gocyclo -over 25 + dupl -t 100
make fmt        # gofumpt
make lint-md    # markdownlint-cli2
make clean      # remove bin/
make release BUMP=patch   # validate, bump VERSION, update CHANGELOG, commit + annotated tag
```

After Go changes run `make build` during iteration and the full `make check`
plus preferably `make test` before completion. Documentation changes require
`make lint-md`. Re-run verification after any later edit; an earlier pass is
stale. Do not use a completion gate as a substitute for running and reading the
full verification yourself.

Tests must not access the network, invoke a real ffprobe, or write real library
paths. New behavior needs focused fail-before/pass-after evidence and edge-case
coverage. Dry-run tests must prove no filesystem mutations, not merely check
printed output.

Commit locally after completed work. Never push without an explicit request.

---

## Project layout

```text
nforename/
├── library.go                # Public facade: Planner/Plan*/Apply
├── library_test.go           # Direct/multi-target/batch library end-to-end tests
├── cmd/nforename/          # Thin direct/multi-target/batch CLI and tests
├── renamer/                  # Public prober, plan/apply, diagnostic contracts
├── internal/config/          # Strict JSON loader, defaults, validation, tests
├── internal/batch/           # Root discovery, unit isolation, folder planning
├── internal/fsstate/         # Shared regular-file and changed-source checks
├── internal/nfo/             # Generic XML tree, surgical streamdetails updates
├── internal/direct/          # Exact resolution, companion plans, safe apply
├── internal/probe/           # ffprobe adapter, Kodi mapping, cache, workers
├── internal/render/          # NFO field paths, aliases, and printf formatting
├── internal/cleanup/         # Ordered RE2/generic cleanup and safe components
├── internal/parallel/        # Bounded read-only planning worker helpers
├── config/
│   └── config.json.example   # Committed example; real config is gitignored
├── scripts/                  # release.sh and commit-driven changelog.sh
├── .github/workflows/        # CI validation and tag-triggered GitHub release
├── CHANGELOG.md              # Generated release history
├── VERSION                   # Release version source of truth
├── docs/DESIGN.md            # Canonical behavior and phased implementation
├── Makefile                  # Canonical verification/build wrappers
├── go.mod                    # module nforename, Go 1.25, stdlib only
└── bin/                      # Build outputs only (gitignored)
```

Future NFO/discovery/template/cleanup/probe helpers must preserve the public
`renamer` package boundary rather than putting the engine in `package main`.

---

## Review and scope

Follow the dev-framework peer-review cadence for non-trivial changes: pattern,
style, correctness, and test-evidence review; write a fresh
`.dev-framework/review.md` naming every changed file. Investigation-only
reviewers do not edit product code.

Do not create a parallel gap register. Settled design questions stay settled.
Park unrelated findings as one dated line in `docs/NOTES.md`, resume the goal,
report parked entries in the final summary, and delete entries when resolved.
