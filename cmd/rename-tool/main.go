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
  rename-tool [--config path] [--dry-run] --file <nfo|media|basename>
  rename-tool [--config path] [--dry-run] --batch [--folder] [--season] [--file] [root]

Flags are boolean; the final path is positional and independent of any flag.
  --file: direct mode (required) or batch file-operation selection
  --batch: batch mode, optionally with --folder/--season/--file and a root
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if batchRequested(args) {
		return runBatch(args, stdout, stderr)
	}
	flags := flag.NewFlagSet("rename-tool", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configPath := flags.String("config", renametool.DefaultConfigPath, "configuration path")
	dryRun := flags.Bool("dry-run", false, "plan without writing")
	file := flags.Bool("file", false, "direct file mode")
	if code, ok := parseArgs(flags, args, stdout, stderr); !ok {
		return code
	}
	positional := flags.Args()
	if !*file || len(positional) != 1 {
		return usageError(stderr, fmt.Errorf("direct mode requires --file and exactly one NFO/media/basename path"))
	}
	planner, err := renametool.NewPlanner(*configPath, nil)
	if err != nil {
		return usageError(stderr, err)
	}
	plan, err := planner.PlanDirect(context.Background(), positional[0])
	if err != nil {
		return itemError(stderr, err)
	}
	return executePlan(plan, *dryRun, stdout, stderr)
}

func batchRequested(args []string) bool {
	for _, argument := range args {
		if argument == "--batch" || strings.HasPrefix(argument, "--batch=") {
			return true
		}
	}
	return false
}

func runBatch(args []string, stdout, stderr io.Writer) int {
	flags := flag.NewFlagSet("rename-tool --batch", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configPath := flags.String("config", renametool.DefaultConfigPath, "configuration path")
	dryRun := flags.Bool("dry-run", false, "plan without writing")
	enabled := flags.Bool("batch", false, "batch mode")
	folder := flags.Bool("folder", false, "folder operation")
	season := flags.Bool("season", false, "season operation")
	file := flags.Bool("file", false, "file operation")
	if code, ok := parseArgs(flags, args, stdout, stderr); !ok {
		return code
	}
	if !*enabled || len(flags.Args()) > 1 {
		return usageError(stderr, fmt.Errorf("batch accepts at most one positional root"))
	}
	planner, err := renametool.NewPlanner(*configPath, nil)
	if err != nil {
		return usageError(stderr, err)
	}
	selection := renametool.Selection{Folder: *folder, Season: *season, File: *file}
	operationFlagSet := false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "folder" || f.Name == "season" || f.Name == "file" {
			operationFlagSet = true
		}
	})
	if !operationFlagSet {
		selection = planner.BatchDefaults()
	}
	root := ""
	if len(flags.Args()) == 1 {
		root = flags.Args()[0]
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
