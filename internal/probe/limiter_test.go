package probe

import (
	"context"
	"sync"
	"testing"
	"time"

	"rename-tool/renamer"
)

func TestLimiterEnforcesWorkerLimit(t *testing.T) {
	t.Parallel()

	started := make(chan struct{}, 3)
	release := make(chan struct{})
	limiter, err := NewLimiter(proberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		started <- struct{}{}
		<-release
		return renamer.ProbeResult{}, nil
	}), 2)
	if err != nil {
		t.Fatal(err)
	}

	var wait sync.WaitGroup
	errors := make(chan error, 3)
	for i := 0; i < 3; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			_, err := limiter.Probe(context.Background(), "synthetic.mkv")
			errors <- err
		}()
	}
	waitForProbeStart(t, started)
	waitForProbeStart(t, started)
	select {
	case <-started:
		t.Fatal("third probe started before a worker became available")
	case <-time.After(50 * time.Millisecond):
	}
	close(release)
	waitForProbeStart(t, started)
	waitDone(t, &wait)
	close(errors)
	for err := range errors {
		if err != nil {
			t.Errorf("Probe: %v", err)
		}
	}
}

func TestLimiterCancellationWhileWaiting(t *testing.T) {
	t.Parallel()

	started := make(chan struct{}, 1)
	release := make(chan struct{})
	limiter, err := NewLimiter(proberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		started <- struct{}{}
		<-release
		return renamer.ProbeResult{}, nil
	}), 1)
	if err != nil {
		t.Fatal(err)
	}
	var wait sync.WaitGroup
	wait.Add(1)
	go func() {
		defer wait.Done()
		_, _ = limiter.Probe(context.Background(), "first.mkv")
	}()
	waitForProbeStart(t, started)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := limiter.Probe(ctx, "second.mkv"); err == nil {
		t.Fatal("waiting Probe ignored context cancellation")
	}
	close(release)
	waitDone(t, &wait)
}

func TestLimiterRejectsNilContext(t *testing.T) {
	t.Parallel()

	limiter, err := NewLimiter(proberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		return renamer.ProbeResult{}, nil
	}), 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := limiter.Probe(nilProbeContext(), "synthetic.mkv"); err == nil {
		t.Fatal("Limiter.Probe accepted a nil context")
	}
}

func nilProbeContext() context.Context {
	return nil
}

func TestNewLimiterValidatesSettings(t *testing.T) {
	t.Parallel()

	prober := proberFunc(func(context.Context, string) (renamer.ProbeResult, error) {
		return renamer.ProbeResult{}, nil
	})
	if _, err := NewLimiter(prober, 0); err == nil {
		t.Fatal("NewLimiter accepted zero workers")
	}
	if _, err := NewLimiter(prober, -1); err == nil {
		t.Fatal("NewLimiter accepted negative workers")
	}
	if _, err := NewLimiter(nil, 1); err == nil {
		t.Fatal("NewLimiter accepted a nil prober")
	}
}

func waitForProbeStart(t *testing.T, started <-chan struct{}) {
	t.Helper()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for probe start")
	}
}

func waitDone(t *testing.T, wait *sync.WaitGroup) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		wait.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for probes to finish")
	}
}
