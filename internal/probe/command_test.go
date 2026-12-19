package probe

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCommandProbeAppendsLiteralMediaPath(t *testing.T) {
	t.Parallel()

	mediaPath := filepath.Join(t.TempDir(), `movie name;$(not-a-shell).mkv`)
	if err := os.WriteFile(mediaPath, []byte("synthetic media"), 0o600); err != nil {
		t.Fatal(err)
	}
	command, err := NewCommand(helperCommand("json"), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	result, err := command.Probe(context.Background(), mediaPath)
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if len(result.Streams) != 1 || result.Streams[0].CodecName != mediaPath {
		t.Fatalf("probe streams = %+v, want literal appended media path", result.Streams)
	}
	if result.Format.Duration != "12.5" {
		t.Errorf("format duration = %q, want 12.5", result.Format.Duration)
	}
}

func TestCommandProbeRejectsInvalidJSON(t *testing.T) {
	t.Parallel()

	for _, mode := range []string{"invalid", "trailing"} {
		t.Run(mode, func(t *testing.T) {
			command, err := NewCommand(helperCommand(mode), 2*time.Second)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := command.Probe(context.Background(), "synthetic.mkv"); err == nil || !strings.Contains(err.Error(), "JSON") {
				t.Fatalf("Probe error = %v, want JSON error", err)
			}
		})
	}
}

func TestCommandProbeReportsProcessFailure(t *testing.T) {
	t.Parallel()

	command, err := NewCommand(helperCommand("fail"), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := command.Probe(context.Background(), "synthetic.mkv"); err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("Probe error = %v, want process failure", err)
	}
}

func TestCommandProbeRejectsOversizedOutput(t *testing.T) {
	t.Parallel()

	command, err := NewCommand(helperCommand("oversized"), 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := command.Probe(context.Background(), "synthetic.mkv"); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("Probe error = %v, want bounded-output error", err)
	}
}

func TestCommandProbeReportsMissingExecutable(t *testing.T) {
	t.Parallel()

	missing := filepath.Join(t.TempDir(), "missing-ffprobe")
	command, err := NewCommand([]string{missing}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := command.Probe(context.Background(), "synthetic.mkv"); err == nil || !strings.Contains(err.Error(), "failed") {
		t.Fatalf("Probe error = %v, want missing executable failure", err)
	}
}

func TestCommandProbeEnforcesTimeout(t *testing.T) {
	t.Parallel()

	command, err := NewCommand(helperCommand("slow"), 40*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if _, err := command.Probe(context.Background(), "synthetic.mkv"); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("Probe error = %v, want timeout", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("timeout returned after %v, want prompt cancellation", elapsed)
	}
}

func TestCommandProbeTimeoutClosesInheritedStdout(t *testing.T) {
	t.Parallel()

	command, err := NewCommand(helperCommand("slow-descendant"), 40*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	started := time.Now()
	if _, err := command.Probe(context.Background(), "synthetic.mkv"); err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("Probe error = %v, want timeout", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("timeout with inherited stdout returned after %v, want bounded pipe wait", elapsed)
	}
}

func TestNewCommandValidatesSettings(t *testing.T) {
	t.Parallel()

	for _, test := range []struct {
		name    string
		argv    []string
		timeout time.Duration
	}{
		{name: "empty argv", timeout: time.Second},
		{name: "empty executable", argv: []string{""}, timeout: time.Second},
		{name: "empty argument", argv: []string{"ffprobe", ""}, timeout: time.Second},
		{name: "zero timeout", argv: []string{"ffprobe"}},
		{name: "negative timeout", argv: []string{"ffprobe"}, timeout: -time.Second},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := NewCommand(test.argv, test.timeout); err == nil {
				t.Fatal("NewCommand succeeded, want error")
			}
		})
	}
}

func TestCommandProbeRejectsEmptyMediaPath(t *testing.T) {
	t.Parallel()

	command, err := NewCommand(helperCommand("json"), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := command.Probe(context.Background(), ""); err == nil {
		t.Fatal("Probe accepted an empty media path")
	}
}

func helperCommand(mode string) []string {
	return []string{os.Args[0], "-test.run=^TestCommandHelperProcess$", "--", mode}
}

func TestCommandHelperProcess(t *testing.T) {
	separator := -1
	for i, argument := range os.Args {
		if argument == "--" {
			separator = i
			break
		}
	}
	if separator < 0 || separator+2 >= len(os.Args) {
		return
	}
	mode := os.Args[separator+1]
	mediaPath := os.Args[len(os.Args)-1]
	switch mode {
	case "json":
		_ = json.NewEncoder(os.Stdout).Encode(map[string]any{
			"streams": []map[string]any{{"codec_type": "audio", "codec_name": mediaPath}},
			"format":  map[string]any{"duration": "12.5"},
		})
		os.Exit(0)
	case "invalid":
		if _, err := fmt.Fprint(os.Stdout, `{not-json`); err != nil {
			os.Exit(8)
		}
		os.Exit(0)
	case "trailing":
		if _, err := fmt.Fprint(os.Stdout, `{}`+`{}`); err != nil {
			os.Exit(8)
		}
		os.Exit(0)
	case "oversized":
		if _, err := os.Stdout.Write(make([]byte, maxProbeOutputBytes+1)); err != nil {
			os.Exit(8)
		}
		os.Exit(0)
	case "fail":
		os.Exit(7)
	case "slow":
		time.Sleep(2 * time.Second)
		os.Exit(0)
	case "slow-descendant":
		child := exec.Command(os.Args[0], "-test.run=^TestCommandPipeDescendant$", "--", "hold")
		child.Stdout = os.Stdout
		child.Stderr = os.Stderr
		if err := child.Start(); err != nil {
			os.Exit(8)
		}
		time.Sleep(2 * time.Second)
		os.Exit(0)
	default:
		os.Exit(9)
	}
}

func TestCommandPipeDescendant(t *testing.T) {
	for i, argument := range os.Args {
		if argument == "--" && i+1 < len(os.Args) && os.Args[i+1] == "hold" {
			time.Sleep(2 * time.Second)
			os.Exit(0)
		}
	}
}
