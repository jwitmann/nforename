// Command rename-tool is the console entry point for NFO-driven media
// renaming. It is a thin adapter over the root renametool library facade.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"rename-tool"
	"rename-tool/renamer"
)

const helpText = `rename-tool — deterministic Kodi-compatible NFO media renamer

Usage:
  rename-tool [--config path] [--dry-run] [--file] <nfo|media|basename>
  rename-tool [--config path] [--dry-run] [--batch] [--folder] [--season] [--file] [root]

Flags are boolean; the final path is positional and independent of any flag.
--batch forces batch mode; an existing directory path also infers batch mode.
--file forces direct mode with one path, or selects batch file operations with
--batch. An existing file or <path>.nfo basename infers direct mode.
Missing or ambiguous paths require --batch or --file.
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

type cliMode int

const (
	modeDirect cliMode = iota
	modeBatch
)

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("rename-tool", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configPath := flags.String("config", renametool.DefaultConfigPath, "configuration path")
	dryRun := flags.Bool("dry-run", false, "plan without writing")
	batchMode := flags.Bool("batch", false, "force batch mode")
	folder := flags.Bool("folder", false, "batch folder operation")
	season := flags.Bool("season", false, "batch season operation")
	file := flags.Bool("file", false, "force direct file mode or select batch file operation")
	if code, ok := parseArgs(flags, args, stdout, stderr); !ok {
		return code
	}
	positional := flags.Args()
	mode, err := resolveMode(*batchMode, *folder, *season, *file, positional)
	if err != nil {
		return usageError(stderr, err)
	}
	operationFlagSet := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "folder" || f.Name == "season" || f.Name == "file" {
			operationFlagSet = true
		}
	})
	planner, err := renametool.NewPlanner(*configPath, nil)
	if err != nil {
		return usageError(stderr, err)
	}
	if mode == modeDirect {
		plan, err := planner.PlanDirect(context.Background(), positional[0])
		if err != nil {
			return itemError(stderr, err)
		}
		return executePlan(plan, *dryRun, stdout, stderr)
	}
	selection := renametool.Selection{Folder: *folder, Season: *season, File: *file}
	if !operationFlagSet {
		selection = planner.BatchDefaults()
	}
	root := ""
	if len(positional) == 1 {
		root = positional[0]
	}
	plan, diagnostics, err := planner.PlanBatch(context.Background(), root, selection)
	if err != nil {
		return itemError(stderr, err)
	}
	hasErrors, err := writeDiagnostics(stderr, diagnostics)
	if err != nil {
		return 1
	}
	code := executePlan(plan, *dryRun, stdout, stderr)
	if hasErrors && code == 0 {
		return 1
	}
	return code
}

func resolveMode(batchMode, folder, season, file bool, positional []string) (cliMode, error) {
	if batchMode || folder || season {
		if len(positional) > 1 {
			return modeBatch, fmt.Errorf("batch accepts at most one positional root")
		}
		return modeBatch, nil
	}
	if file {
		if len(positional) != 1 {
			return modeDirect, fmt.Errorf("direct mode requires --file and exactly one NFO/media/basename path")
		}
		return modeDirect, nil
	}
	if len(positional) == 0 {
		return modeDirect, fmt.Errorf("specify --batch, --file, or a positional path")
	}
	if len(positional) > 1 {
		return modeDirect, fmt.Errorf("expected at most one positional path")
	}
	path := positional[0]
	info, err := os.Stat(path)
	switch {
	case err == nil && info.IsDir():
		return modeBatch, nil
	case err == nil:
		return modeDirect, nil
	case !errors.Is(err, os.ErrNotExist):
		return modeDirect, fmt.Errorf("inspect positional path %s: %w", path, err)
	}
	if _, nfoErr := os.Stat(path + ".nfo"); nfoErr == nil {
		return modeDirect, nil
	}
	return modeDirect, fmt.Errorf("cannot infer mode for %s: pass --batch or --file", path)
}

// parseArgs reports whether to continue execution. Requested help prints the
// help text and exits 0 regardless of which other flags are present.
func parseArgs(flags *flag.FlagSet, args []string, stdout, stderr io.Writer) (int, bool) {
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			if _, writeErr := io.WriteString(stdout, helpText); writeErr != nil {
				return 1, false
			}
			return 0, false
		}
		return usageError(stderr, err), false
	}
	return 0, true
}

func executePlan(plan *renametool.Plan, dryRun bool, stdout, stderr io.Writer) int {
	if dryRun {
		if err := writeOperations(stdout, plan.Operations(), true); err != nil {
			return 1
		}
		return 0
	}
	result, err := plan.Apply()
	if len(result.Completed) != 0 {
		if writeErr := writeOperations(stdout, result.Completed, false); writeErr != nil {
			return 1
		}
	}
	if err != nil {
		return itemError(stderr, err)
	}
	if len(result.Completed) == 0 {
		if _, err := io.WriteString(stdout, "no actions\n"); err != nil {
			return 1
		}
	}
	return 0
}

func writeDiagnostics(writer io.Writer, diagnostics []renamer.Diagnostic) (bool, error) {
	hasErrors := false
	for _, diagnostic := range diagnostics {
		if diagnostic.Kind == renamer.DiagnosticError {
			hasErrors = true
		}
		if _, err := fmt.Fprintf(writer, "%s %s: %s\n", diagnostic.Kind, diagnostic.Path, diagnostic.Message); err != nil {
			return hasErrors, err
		}
	}
	return hasErrors, nil
}

func writeOperations(writer io.Writer, operations []renamer.Operation, dryRun bool) error {
	if len(operations) == 0 {
		_, err := io.WriteString(writer, "no actions\n")
		return err
	}
	var output strings.Builder
	for _, operation := range operations {
		switch operation.Kind {
		case renamer.OperationNFOUpdate:
			if dryRun {
				fmt.Fprintf(&output, "would update NFO %s\n", operation.OldPath)
			} else {
				fmt.Fprintf(&output, "updated NFO %s\n", operation.OldPath)
			}
		case renamer.OperationRename:
			if dryRun {
				fmt.Fprintf(&output, "would rename %s -> %s\n", operation.OldPath, operation.NewPath)
			} else {
				fmt.Fprintf(&output, "renamed %s -> %s\n", operation.OldPath, operation.NewPath)
			}
		}
	}
	_, err := io.WriteString(writer, output.String())
	return err
}

func usageError(stderr io.Writer, err error) int {
	if _, writeErr := fmt.Fprintf(stderr, "rename-tool: %v\n", err); writeErr != nil {
		return 1
	}
	return 2
}

func itemError(stderr io.Writer, err error) int {
	_, _ = fmt.Fprintf(stderr, "rename-tool: %v\n", err)
	return 1
}
