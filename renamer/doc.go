// Package renamer is the importable core seam for NFO-driven rename planning
// and execution. The console command is intentionally a thin adapter.
//
// Steps 1-3 implement NFO/render/cleanup and probing primitives, the public
// Prober contract, and public plan/apply data contracts for direct file work.
// Later phases add batch request and diagnostic APIs; filesystem discovery, XML,
// templates, configuration, and ffprobe execution remain separate concerns.
package renamer
