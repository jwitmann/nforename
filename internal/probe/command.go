// Package probe executes ffprobe-compatible commands and maintains Kodi
// streamdetails in existing NFO documents.
package probe

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"time"

	"rename-tool/renamer"
)

const maxProbeOutputBytes = 4 << 20

// Command executes one configured ffprobe-compatible argv directly. The media
// path is appended as one literal argument; no shell is involved.
type Command struct {
	argv    []string
	timeout time.Duration
}

// NewCommand validates and copies an ffprobe-compatible command configuration.
func NewCommand(argv []string, timeout time.Duration) (*Command, error) {
	if len(argv) == 0 {
		return nil, fmt.Errorf("probe command must not be empty")
	}
	for _, argument := range argv {
		if argument == "" {
			return nil, fmt.Errorf("probe command must not contain empty arguments")
		}
	}
	if timeout <= 0 {
		return nil, fmt.Errorf("probe timeout must be positive")
	}
	return &Command{argv: append([]string(nil), argv...), timeout: timeout}, nil
}

type limitedOutput struct {
	data     bytes.Buffer
	limit    int
	overflow bool
}

func (b *limitedOutput) Write(p []byte) (int, error) {
	if b.overflow {
		return len(p), nil
	}
	remaining := b.limit - b.data.Len()
	if len(p) > remaining {
		if remaining > 0 {
			_, _ = b.data.Write(p[:remaining])
		}
		b.overflow = true
		return len(p), nil
	}
	_, _ = b.data.Write(p)
	return len(p), nil
}

// Probe executes the configured command, enforcing the per-file timeout,
// bounded output, and decoding exactly one ffprobe-compatible JSON document.
func (c *Command) Probe(ctx context.Context, mediaPath string) (renamer.ProbeResult, error) {
	var result renamer.ProbeResult
	if mediaPath == "" {
		return result, fmt.Errorf("probe media path must not be empty")
	}
	if ctx == nil {
		return result, fmt.Errorf("probe context must not be nil")
	}
	probeCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	arguments := append([]string(nil), c.argv[1:]...)
	arguments = append(arguments, mediaPath)
	command := exec.CommandContext(probeCtx, c.argv[0], arguments...)
	// A descendant can inherit stdout and outlive the direct process. Bound the
	// post-cancellation pipe wait so it cannot defeat the per-file timeout.
	command.WaitDelay = 100 * time.Millisecond
	output := limitedOutput{limit: maxProbeOutputBytes}
	command.Stdout = &output
	err := command.Run()
	if err != nil {
		if ctx.Err() != nil {
			return result, fmt.Errorf("probe canceled for %s: %w", mediaPath, ctx.Err())
		}
		if errors.Is(probeCtx.Err(), context.DeadlineExceeded) {
			return result, fmt.Errorf("probe timed out for %s after %s", mediaPath, c.timeout)
		}
		if output.overflow {
			return result, fmt.Errorf("probe output for %s exceeds %d bytes", mediaPath, maxProbeOutputBytes)
		}
		return result, fmt.Errorf("probe failed for %s: %w", mediaPath, err)
	}
	if output.overflow {
		return result, fmt.Errorf("probe output for %s exceeds %d bytes", mediaPath, maxProbeOutputBytes)
	}

	decoder := json.NewDecoder(bytes.NewReader(output.data.Bytes()))
	var decoded *renamer.ProbeResult
	if err := decoder.Decode(&decoded); err != nil {
		return result, fmt.Errorf("decode ffprobe JSON for %s: %w", mediaPath, err)
	}
	if decoded == nil {
		return result, fmt.Errorf("decode ffprobe JSON for %s: top-level value is null", mediaPath)
	}
	var trailing any
	if err := decoder.Decode(&trailing); !errors.Is(err, io.EOF) {
		if err == nil {
			return result, fmt.Errorf("decode ffprobe JSON for %s: multiple JSON values", mediaPath)
		}
		return result, fmt.Errorf("decode ffprobe JSON for %s: invalid trailing data: %w", mediaPath, err)
	}
	return *decoded, nil
}
