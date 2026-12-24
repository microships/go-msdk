package retry

import (
	"math/rand/v2"
	"time"
)

// Backoff receives the one-based retry number. Nonpositive delays are immediate.
type Backoff func(retry uint32) time.Duration

// Linear returns min(step * retry, limit). Nonpositive inputs disable the delay.
func Linear(step, limit time.Duration) Backoff {
	return func(n uint32) time.Duration {
		if n == 0 || step <= 0 || limit <= 0 {
			return 0
		}
		if step > limit/time.Duration(n) {
			return limit
		}
		return step * time.Duration(n)
	}
}

// Exponential returns min(initial * 2^(retry-1), limit) without overflowing.
func Exponential(initial, limit time.Duration) Backoff {
	return func(n uint32) time.Duration {
		if n == 0 || initial <= 0 || limit <= 0 {
			return 0
		}
		shift := n - 1
		if initial > limit>>shift {
			return limit
		}
		return initial << shift
	}
}

// FullJitter samples uniformly from [0, base(retry)) at nanosecond precision.
// The random source is for scheduling only. A nil base yields a nil backoff.
func FullJitter(base Backoff) Backoff {
	if base == nil {
		return nil
	}
	return func(n uint32) time.Duration {
		upper := base(n)
		if upper <= 0 {
			return 0
		}
		return time.Duration(rand.Int64N(int64(upper)))
	}
}
