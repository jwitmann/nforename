// Package renamer is the leaf contract layer for NFO-driven rename planning
// and execution: prober, plan/apply, selection, and diagnostic types. The
// root module package (renametool) composes the internal planners over these
// contracts for library callers, and the console command is a thin adapter
// over the same planners.
//
// Steps 1-5 implement NFO/render/cleanup and probing primitives, direct plus
// batch movie/show workflows, and file-focused music-video renaming. Filesystem
// discovery, XML, templates, configuration, and ffprobe execution remain
// separate concerns.
package renamer
