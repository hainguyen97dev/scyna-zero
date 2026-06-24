package resilience

import (
	"context"
	"time"
)

// Do runs fn with a timeout; returns the context error if the deadline is exceeded before fn completes.
func Do(ctx context.Context, d time.Duration, fn func() error) error {
	if d > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d)
		defer cancel()
	}
	done := make(chan error, 1)
	go func() { done <- fn() }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
