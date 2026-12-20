// Command nforename is the console entry point for NFO-driven media
// renaming. It is a thin adapter over the root nforename library facade.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"nforename"
	"nforename/renamer"
)

const helpText = `nforename — deterministic Kodi-compatible NFO media renamer

Usage:
  nforename [--config path] [--dry-run] [--batch] [--folder] [--season] [--file] <path>...
  nforename --version

One or more positional file-or-directory paths are required.
  directory paths    batch-scan those roots as one batch (or use --batch)
  file/NFO/basename paths  target those media units together as one plan
Do not mix directories and files in one invocation.
Flags are boolean operation/level selectors: --folder, --season, --file.
With no operation flags, configured batch defaults apply.
`

var version = "dev"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

type cliMode int

const (
	modeDirect cliMode = iota
	modeBatch
)

func run(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("nforename", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configPath := flags.String("config", nforename.DefaultConfigPath, "configuration path")
	dryRun := flags.Bool("dry-run", false, "plan without writing")
	batchMode := flags.Bool("batch", false, "force batch mode")
	folder := flags.Bool("folder", false, "folder operation")
	season := flags.Bool("season", false, "season operation")
	file := flags.Bool("file", false, "file operation")
	showVersion := flags.Bool("version", false, "print version and exit")
	if code, ok := parseArgs(flags, args, stdout, stderr); !ok {
		return code
	}
	if *showVersion {
		if _, err := fmt.Fprintf(stdout, "nforename %s\n", version); err != nil {
			return 1
		}
		return 0
	}
	positional := flags.Args()
	mode, err := resolveMode(*batchMode, positional)
	if err != nil {
		return usageError(stderr, err)
	}
	operationFlagSet := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "folder" || f.Name == "season" || f.Name == "file" {
			operationFlagSet = true
		}
	})
	planner, err := nforename.NewPlanner(*configPath, nil)
	if err != nil {
		return usageError(stderr, err)
	}
	selection := nforename.Selection{Folder: *folder, Season: *season, File: *file}
	if !operationFlagSet {
		selection = planner.BatchDefaults()
	}
	var plan *nforename.Plan
	var diagnostics []renamer.Diagnostic
	if mode == modeDirect {
		if len(positional) == 1 {
			plan, diagnostics, err = planner.PlanTarget(context.Background(), positional[0], selection)
		} else {
			plan, diagnostics, err = planner.PlanTargets(context.Background(), positional, selection)
		}
	} else if len(positional) == 1 {
		plan, diagnostics, err = planner.PlanBatch(context.Background(), positional[0], selection)
	} else {
		plan, diagnostics, err = planner.PlanBatchRoots(context.Background(), positional, selection)
	}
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

func resolveMode(batchMode bool, positional []string) (cliMode, error) {
	if len(positional) == 0 {
		return modeDirect, fmt.Errorf("one or more file or directory paths are required")
	}
	if batchMode {
		return modeBatch, nil
	}
	directories := 0
	for _, path := range positional {
		info, err := os.Stat(path)
		if err == nil && info.IsDir() {
			directories++
		}
	}
	switch directories {
	case 0:
		return modeDirect, nil
	case len(positional):
		return modeBatch, nil
	default:
		return modeDirect, fmt.Errorf("cannot mix directory and file paths; run directories and files separately")
	}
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

func executePlan(plan *nforename.Plan, dryRun bool, stdout, stderr io.Writer) int {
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
	if _, writeErr := fmt.Fprintf(stderr, "nforename: %v\n", err); writeErr != nil {
		return 1
	}
	return 2
}

func itemError(stderr io.Writer, err error) int {
	_, _ = fmt.Fprintf(stderr, "nforename: %v\n", err)
	return 1
}
