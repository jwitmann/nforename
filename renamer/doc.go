// Package renamer is the importable core seam for NFO-driven rename planning
// and execution. The console command is intentionally a thin adapter.
//
// Step 0 establishes this package boundary only. Later phases expose request,
// plan, diagnostic, prober, and apply APIs here; filesystem discovery, XML,
// templates, configuration, and ffprobe execution remain separate concerns.
package renamer
