package main

import (
	"bytes"
	"io"
	"strings"
	"testing"
)

func TestRunHelp(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"--help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("run --help code = %d, want 0; stderr = %q", code, stderr.String())
	}
	for _, want := range []string{"--batch", "--file", "<path>", "file-or-directory path"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("help does not contain %q: %q", want, stdout.String())
		}
	}
	if stderr.Len() != 0 {
		t.Errorf("help stderr = %q, want empty", stderr.String())
	}
}

func TestRunVersion(t *testing.T) {
	t.Parallel()

	var stdout, stderr bytes.Buffer
	if code := run([]string{"--version"}, &stdout, &stderr); code != 0 {
		t.Fatalf("version code = %d, stderr = %q", code, stderr.String())
	}
	if got, want := strings.TrimSpace(stdout.String()), "nforename "+version; got != want {
		t.Fatalf("version output = %q, want %q", got, want)
	}
	if stderr.Len() != 0 {
		t.Errorf("version stderr = %q, want empty", stderr.String())
	}
}

func TestRunOutputFailure(t *testing.T) {
	if code := run([]string{"--help"}, failingWriter{}, io.Discard); code != 1 {
		t.Errorf("help write failure code = %d, want 1", code)
	}
	if code := run(nil, io.Discard, failingWriter{}); code != 1 {
		t.Errorf("diagnostic write failure code = %d, want 1", code)
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) {
	return 0, io.ErrClosedPipe
}

func TestRunRejectsInvalidUsage(t *testing.T) {
	for _, args := range [][]string{nil, {"--file"}, {"--file", "movie", "extra"}, {"--file=false", "movie"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("run(%v) code = %d, want 2", args, code)
		}
	}
}
