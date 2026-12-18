// Command rename-tool is the console entry point for NFO-driven media
// renaming. Step 3 exposes exact direct-file execution; batch workflows remain
// unimplemented and are rejected explicitly.
package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"rename-tool/internal/config"
	"rename-tool/internal/direct"
	"rename-tool/internal/probe"
	"rename-tool/renamer"
)

const helpText = `rename-tool — deterministic Kodi-compatible NFO media renamer

Usage:
  rename-tool [--config path] [--dry-run] --file <nfo|media|basename>

Batch usage (not implemented yet):
  rename-tool [--config path] [--dry-run] --batch [--folder] [--season] [--file] [root]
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
	flags := flag.NewFlagSet("rename-tool", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	configPath := flags.String("config", config.DefaultPath, "configuration path")
	dryRun := flags.Bool("dry-run", false, "plan without writing")
	file := flags.String("file", "", "direct NFO, media, or basename")
	batch := flags.Bool("batch", false, "batch mode")
	folder := flags.Bool("folder", false, "folder operation")
	season := flags.Bool("season", false, "season operation")
	if err := flags.Parse(args); err != nil {
		return usageError(stderr, err)
	}
	if *batch || *folder || *season {
		return usageError(stderr, fmt.Errorf("batch, folder, and season workflows are not implemented yet"))
	}
	if *file == "" || len(flags.Args()) != 0 {
		return usageError(stderr, fmt.Errorf("exactly one direct --file path is required"))
	}
	cfg, err := config.Load(*configPath)
	if err != nil {
		return usageError(stderr, err)
	}
	cache, err := configuredProbeCache(cfg)
	if err != nil {
		return usageError(stderr, err)
	}
	planner := direct.Planner{Config: cfg, Cache: cache}
	plan, err := planner.Plan(context.Background(), *file)
	if err != nil {
		return itemError(stderr, err)
	}
	if *dryRun {
		if err := writeOperations(stdout, plan.Core.Operations, true); err != nil {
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

func configuredProbeCache(cfg *config.Config) (*probe.Cache, error) {
	if cfg.Probe.Refresh == config.RefreshNever {
		return &probe.Cache{}, nil
	}
	command, err := probe.NewCommand(cfg.Probe.Command, time.Duration(cfg.Probe.TimeoutSeconds)*time.Second)
	if err != nil {
		return nil, err
	}
	limiter, err := probe.NewLimiter(command, cfg.Probe.Workers)
	if err != nil {
		return nil, err
	}
	return &probe.Cache{Prober: limiter}, nil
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
