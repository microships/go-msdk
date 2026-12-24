// Package ratelimit implements an exact, in-process sliding window per key.
// Each admission counts for the entire window. There is no release operation.
package ratelimit

import (
	"context"
	"errors"
	"sync"
	"time"
)

// Policy applies independently to each key. All three values must be positive.
type Policy struct {
	Limit   int // Maximum admissions per key in a rolling window.
	Window  time.Duration
	MaxKeys int // Maximum number of keys with live tickets.
}

// Decision reports the result of an attempt at the instant it was made.
type Decision struct {
	Allowed    bool
	Remaining  int           // Unused slots for this key after the attempt.
	RetryAfter time.Duration // Earliest possible retry after denial, otherwise zero.
}

// ErrCapacity means a new key cannot be tracked without evicting live tickets.
// Existing keys continue to work. Wait also returns this error immediately.
var ErrCapacity = errors.New("ratelimit: too many active keys")

// Limiter is safe for concurrent use. Construct it with New and share the pointer.
// A limiter must not be copied after first use.
type Limiter struct {
	mu     sync.Mutex
	policy Policy
	keys   map[string]*history
	// One pointer per admission, in global order. The corresponding timestamp
	// is always the first one in that key's queue when it reaches the front.
	order []*history
}

type history struct {
	key   string
	times []time.Time
}

// New creates an empty limiter with its own independent budgets.
func New(p Policy) (*Limiter, error) {
	if p.Limit <= 0 || p.Window <= 0 || p.MaxKeys <= 0 {
		return nil, errors.New("ratelimit: limit, window and max keys must be positive")
	}
	return &Limiter{policy: p, keys: make(map[string]*history)}, nil
}

// TryAcquire admits one ticket if the key has space. A denial consumes nothing.
func (l *Limiter) TryAcquire(key string) (Decision, error) {
	return l.acquire(context.Background(), key)
}

// Wait retries on window denial until admitted, canceled or out of key capacity.
// Sleepers do not hold the lock or reserve tickets. Admission order is not FIFO.
func (l *Limiter) Wait(ctx context.Context, key string) (Decision, error) {
	for {
		d, err := l.acquire(ctx, key)
		if err != nil || d.Allowed {
			return d, err
		}
		select {
		case <-ctx.Done():
			return Decision{}, ctx.Err()
		case <-time.After(d.RetryAfter):
		}
	}
}

func (l *Limiter) acquire(ctx context.Context, key string) (Decision, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	// Sample time under the same lock as insertion to keep both queues ordered.
	now := time.Now()
	l.expire(now)
	if err := ctx.Err(); err != nil {
		return Decision{}, err
	}
	h := l.keys[key]
	if h == nil {
		if len(l.keys) >= l.policy.MaxKeys {
			return Decision{}, ErrCapacity
		}
		h = &history{key: key}
		l.keys[key] = h
	}
	if len(h.times) == l.policy.Limit {
		return Decision{RetryAfter: l.policy.Window - now.Sub(h.times[0])}, nil
	}
	h.times = append(h.times, now)
	l.order = append(l.order, h)
	return Decision{Allowed: true, Remaining: l.policy.Limit - len(h.times)}, nil
}

// expire retains exactly (now - Window, now]. No work runs between attempts.
func (l *Limiter) expire(now time.Time) {
	for len(l.order) > 0 {
		h := l.order[0]
		if now.Sub(h.times[0]) < l.policy.Window {
			break
		}
		l.order[0] = nil
		l.order = l.order[1:]
		h.times = h.times[1:]
		if len(h.times) == 0 {
			delete(l.keys, h.key)
		}
	}
}
