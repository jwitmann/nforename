package probe

import (
	"context"
	"fmt"

	"rename-tool/renamer"
)

// Limiter bounds concurrent calls to a Prober. Context cancellation also
// interrupts callers waiting for a worker slot.
type Limiter struct {
	prober renamer.Prober
	slots  chan struct{}
}

// NewLimiter wraps prober with a fixed worker limit.
func NewLimiter(prober renamer.Prober, workers int64) (*Limiter, error) {
	if prober == nil {
		return nil, fmt.Errorf("probe worker limiter requires a prober")
	}
	if workers <= 0 {
		return nil, fmt.Errorf("probe workers must be positive")
	}
	capacity := int(workers)
	if capacity <= 0 || int64(capacity) != workers {
		return nil, fmt.Errorf("probe workers value %d is too large", workers)
	}
	return &Limiter{prober: prober, slots: make(chan struct{}, capacity)}, nil
}

// Probe acquires one worker slot and delegates to the wrapped prober.
func (l *Limiter) Probe(ctx context.Context, mediaPath string) (renamer.ProbeResult, error) {
	var result renamer.ProbeResult
	if ctx == nil {
		return result, fmt.Errorf("probe worker limiter requires a non-nil context")
	}
	if l == nil || l.prober == nil {
		return result, fmt.Errorf("probe worker limiter is uninitialized")
	}
	select {
	case l.slots <- struct{}{}:
		defer func() { <-l.slots }()
	case <-ctx.Done():
		return result, ctx.Err()
	}
	return l.prober.Probe(ctx, mediaPath)
}
