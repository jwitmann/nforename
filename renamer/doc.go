// Package renamer is the importable core seam for NFO-driven rename planning
// and execution. The console command is intentionally a thin adapter.
//
// Steps 1-5 implement NFO/render/cleanup and probing primitives, public Prober
// and plan/apply/diagnostic contracts, direct plus batch movie/show workflows,
// and file-focused music-video renaming. Filesystem discovery, XML, templates,
// configuration, and ffprobe execution remain separate concerns.
package renamer
