// Command rename-tool is the console entry point for NFO-driven media
// renaming. The step-0 bootstrap intentionally exposes help only; the
// planning and write engine lands in the phases recorded in docs/DESIGN.md.
package main

import (
	"io"
	"os"
)

const helpText = `rename-tool — deterministic Kodi-compatible NFO media renamer

Planned usage (not implemented in the step-0 bootstrap):
  rename-tool [--config path] [--dry-run] --batch [--folder] [--season] [--file] [root]
  rename-tool [--config path] [--dry-run] --file <nfo|media|basename>
`

const scaffoldMessage = `rename-tool: bootstrap scaffold; the rename engine is not implemented yet
See docs/DESIGN.md for the settled contract and implementation phases.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		if _, err := io.WriteString(stdout, helpText); err != nil {
			return 1
		}
		return 0
	}
	if _, err := io.WriteString(stderr, scaffoldMessage); err != nil {
		return 1
	}
	return 2
}
