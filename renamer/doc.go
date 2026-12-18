// Package renamer is the importable core seam for NFO-driven rename planning
// and execution. The console command is intentionally a thin adapter.
//
// Steps 1-2 implement internal XML, template, cleanup, and probing primitives
// behind this package boundary, including the public Prober contract. Later
// phases expose request, plan, diagnostic, and apply APIs here; filesystem
// discovery, XML, templates, configuration, and ffprobe execution remain
// separate concerns.
package renamer
