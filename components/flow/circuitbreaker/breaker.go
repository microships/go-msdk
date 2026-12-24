// Package circuitbreaker prevents calls to an unhealthy dependency.
// Share one Breaker per dependency or operation across callers.
package circuitbreaker

import (
	"context"
	"errors"
	"sync"
	"time"
)

// ErrOpen means the operation was not invoked. It also covers a busy probe.
var ErrOpen = errors.New("circuit breaker: open")

// Policy counts selected failures completed in (now - Window, now].
// Each opening lasts exactly OpenFor, including after a failed probe.
type Policy struct {
	FailureThreshold int
	Window           time.Duration
	OpenFor          time.Duration
}

// State describes whether the breaker admits traffic.
type State uint8

const (
	Closed State = iota
	Open
	HalfOpen
)

// Outcome classifies a completed call independently of the transport.
type Outcome uint8

const (
	Ignore Outcome = iota // No evidence. Allow another probe if necessary.
	Success
	Failure
)

// Breaker is safe for concurrent use. Construct it with New and share the pointer.
type Breaker struct {
	policy     Policy
	mu         sync.Mutex
	generation uint64
	failures   []time.Time
	openedAt   time.Time
	probing    bool
}

func New(p Policy) (*Breaker, error) {
	if p.FailureThreshold <= 0 || p.Window <= 0 || p.OpenFor <= 0 {
		return nil, errors.New("circuit breaker: threshold, window and open duration must be positive")
	}
	return &Breaker{policy: p}, nil
}

// State reports the current phase without reserving the half-open probe.
func (b *Breaker) State() State {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.state(time.Now())
}

func (b *Breaker) state(now time.Time) State {
	if b.openedAt.IsZero() {
		return Closed
	}
	if now.Sub(b.openedAt) < b.policy.OpenFor {
		return Open
	}
	return HalfOpen
}

func (b *Breaker) admit() (uint64, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	switch b.state(time.Now()) {
	case Open:
		return 0, ErrOpen
	case HalfOpen:
		if b.probing {
			return 0, ErrOpen
		}
		b.probing = true
	}
	return b.generation, nil
}

func (b *Breaker) finish(generation uint64, outcome Outcome) {
	b.mu.Lock()
	defer b.mu.Unlock()
	// A late completion from before the trip cannot change the new circuit.
	if b.generation != generation {
		return
	}
	now := time.Now()
	if b.probing {
		b.probing = false
		switch outcome {
		case Success:
			b.openedAt = time.Time{}
		case Failure:
			b.openedAt = now
		}
		return
	}
	if outcome != Failure {
		return
	}
	for len(b.failures) > 0 && now.Sub(b.failures[0]) >= b.policy.Window {
		b.failures = b.failures[1:]
	}
	b.failures = append(b.failures, now)
	if len(b.failures) >= b.policy.FailureThreshold {
		b.generation++
		b.failures = nil
		b.openedAt = now
	}
}

// Run counts only errors selected by isFailure. Unselected errors are neutral.
func Run[T any](ctx context.Context, b *Breaker, work func(context.Context) (T, error), isFailure func(error) bool) (T, error) {
	return RunWhen(ctx, b, work, func(_ T, err error) Outcome {
		if err == nil {
			return Success
		}
		if isFailure != nil && isFailure(err) {
			return Failure
		}
		return Ignore
	})
}

// RunWhen lets a classifier inspect the result as well as the error.
// Work and classification run without the lock. Panics propagate. Caller
// cancellation and panics free a probe without changing dependency health.
func RunWhen[T any](ctx context.Context, b *Breaker, work func(context.Context) (T, error), classify func(T, error) Outcome) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	generation, err := b.admit()
	if err != nil {
		return zero, err
	}
	outcome := Ignore
	defer func() { b.finish(generation, outcome) }()
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	value, err := work(ctx)
	if ctx.Err() == nil {
		outcome = classify(value, err)
	}
	return value, err
}
