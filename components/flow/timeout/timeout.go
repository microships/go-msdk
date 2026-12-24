// Package timeout gives each operation its own deadline within its caller's budget.
package timeout

import (
	"context"
	"errors"
	"time"
)

// Policy is immutable and can be shared by concurrent calls.
type Policy struct{ duration time.Duration }

// New validates the duration at startup. The zero value has no time budget.
func New(duration time.Duration) (Policy, error) {
	if duration <= 0 {
		return Policy{}, errors.New("timeout: duration must be positive")
	}
	return Policy{duration: duration}, nil
}

// Duration returns the configured limit for a single call.
func (p Policy) Duration() time.Duration { return p.duration }

// Context derives a fresh context. The earlier of the parent and policy
// deadlines wins. Always call cancel, even when work completes early.
func (p Policy) Context(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(parent, p.duration)
}

// Run invokes work synchronously. It skips canceled calls, releases the timer
// and discards late results. Work must observe ctx to stop promptly.
func Run[T any](parent context.Context, p Policy, work func(context.Context) (T, error)) (T, error) {
	ctx, cancel := p.Context(parent)
	defer cancel()
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	value, err := work(ctx)
	if cause := ctx.Err(); cause != nil {
		return zero, cause
	}
	return value, err
}
