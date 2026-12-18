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
	for _, want := range []string{"--batch", "--dry-run", "--file <nfo|media|basename>"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("help does not contain %q: %q", want, stdout.String())
		}
	}
	if stderr.Len() != 0 {
		t.Errorf("help stderr = %q, want empty", stderr.String())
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

func TestRunBootstrapRejectsExecution(t *testing.T) {
	for _, args := range [][]string{nil, {"--batch"}, {"--file", "movie"}} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("run(%v) code = %d, want 2", args, code)
		}
		if !strings.Contains(stderr.String(), "not implemented") {
			t.Errorf("run(%v) stderr = %q, want explicit scaffold status", args, stderr.String())
		}
	}
}
