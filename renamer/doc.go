// Package renamer is the importable core seam for NFO-driven rename planning
// and execution. The console command is intentionally a thin adapter.
//
// Steps 1-4 implement NFO/render/cleanup and probing primitives, public Prober
// and plan/apply/diagnostic contracts, and direct plus batch movie/show
// workflows. Filesystem discovery, XML, templates, configuration, and ffprobe
// execution remain separate concerns.
package renamer
