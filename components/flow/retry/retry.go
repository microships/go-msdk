// Package retry repeats explicitly selected operations within a caller's context.
package retry

import (
	"context"
	"errors"
	"time"
)

// Policy is reusable. MaxRetries excludes the initial attempt. A zero-value
// policy calls work once. Shared backoff functions must be concurrency-safe.
type Policy struct {
	MaxRetries uint32
	Backoff    Backoff
}

// Decision optionally supplies a minimum delay, such as a server hint.
type Decision struct {
	Retry    bool
	MinDelay time.Duration
}

// Run retries only errors accepted by retryIf. Success always stops the loop.
// Work receives the same parent context on each call.
func Run[T any](ctx context.Context, p Policy, work func(context.Context) (T, error), retryIf func(error) bool) (T, error) {
	return RunWhen(ctx, p, work, func(_ T, err error) Decision {
		return Decision{Retry: err != nil && retryIf != nil && retryIf(err)}
	})
}

// RunWhen also supports retryable values, including successful HTTP exchanges
// with transient status codes. decide runs only if a retry remains. When it
// requests a retry it must release any resources owned by the discarded result.
// The last result is returned unchanged, without an extra delay.
func RunWhen[T any](ctx context.Context, p Policy, work func(context.Context) (T, error), decide func(T, error) Decision) (T, error) {
	var zero T
	if p.MaxRetries > 0 && p.Backoff == nil {
		return zero, errors.New("retry: missing backoff")
	}
	for retries := uint32(0); ; retries++ {
		if err := ctx.Err(); err != nil {
			return zero, err
		}
		value, err := work(ctx)
		if retries == p.MaxRetries || decide == nil {
			return value, err
		}
		decision := decide(value, err)
		if !decision.Retry {
			return value, err
		}
		delay := max(p.Backoff(retries+1), decision.MinDelay)
		if delay > 0 {
			select {
			case <-ctx.Done():
				return zero, ctx.Err()
			case <-time.After(delay):
			}
		}
	}
}
