package circuitbreaker_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	cb "github.com/microships/go-msdk/components/flow/circuitbreaker"
)

var failed = errors.New("dependency failed")
var ignored = errors.New("unrelated")

func breaker(t *testing.T, threshold int) *cb.Breaker {
	t.Helper()
	b, err := cb.New(cb.Policy{FailureThreshold: threshold, Window: 10 * time.Second, OpenFor: 3 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func call(b *cb.Breaker, err error) error {
	_, result := cb.Run(context.Background(), b, func(context.Context) (int, error) { return 42, err }, func(e error) bool { return e == failed })
	return result
}

func TestPolicy(t *testing.T) {
	for _, p := range []cb.Policy{
		{Window: 1, OpenFor: 1}, {FailureThreshold: 1, OpenFor: 1}, {FailureThreshold: 1, Window: 1},
	} {
		if _, err := cb.New(p); err == nil {
			t.Fatal("accepted invalid policy")
		}
	}
}

func TestWindowAndRecovery(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := breaker(t, 2)
		if call(b, failed) != failed {
			t.Fatal("lost original failure")
		}
		time.Sleep(10 * time.Second)
		call(b, failed)
		if b.State() != cb.Closed {
			t.Fatal("expired failure counted")
		}
		call(b, nil)
		call(b, ignored)
		if call(b, failed) != failed || b.State() != cb.Open {
			t.Fatal("window did not trip")
		}
		for range 3 {
			time.Sleep(3*time.Second - time.Nanosecond)
			_, err := cb.Run(t.Context(), b, func(context.Context) (int, error) { t.Fatal("invoked while open"); return 0, nil }, nil)
			if !errors.Is(err, cb.ErrOpen) {
				t.Fatal(err)
			}
			time.Sleep(time.Nanosecond)
			if b.State() != cb.HalfOpen {
				t.Fatal("cooldown grew or was extended by rejections")
			}
			if call(b, failed) != failed || b.State() != cb.Open {
				t.Fatal("failed probe")
			}
		}
		time.Sleep(3 * time.Second)
		if call(b, ignored) != ignored || b.State() != cb.HalfOpen {
			t.Fatal("neutral probe")
		}
		if call(b, nil) != nil || b.State() != cb.Closed {
			t.Fatal("recovery")
		}
		call(b, failed)
		if b.State() != cb.Closed {
			t.Fatal("stale failure survived recovery")
		}
	})
}

func TestSingleProbeAndStaleCompletion(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := breaker(t, 1)
		start := func(result error) (chan struct{}, chan error) {
			release := make(chan struct{})
			done := make(chan error, 1)
			go func() {
				_, err := cb.Run(t.Context(), b, func(context.Context) (int, error) { <-release; return 0, result }, func(error) bool { return true })
				done <- err
			}()
			synctest.Wait()
			return release, done
		}
		old, oldDone := start(failed)
		call(b, failed)
		time.Sleep(3 * time.Second)
		probe, done := start(nil)
		for range 32 {
			go func() {
				if err := call(b, nil); err != cb.ErrOpen {
					t.Error("extra probe admitted")
				}
			}()
		}
		synctest.Wait()
		close(probe)
		if <-done != nil || b.State() != cb.Closed {
			t.Fatal("probe did not recover")
		}
		close(old)
		if <-oldDone != failed || b.State() != cb.Closed {
			t.Fatal("stale operation reopened breaker")
		}
	})
}

func TestAbandonedProbe(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		b := breaker(t, 1)
		call(b, failed)
		time.Sleep(3 * time.Second)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		_, _ = cb.Run(ctx, b, func(context.Context) (int, error) { cancel(); return 0, ctx.Err() }, func(error) bool { return true })
		if b.State() != cb.HalfOpen {
			t.Fatal("counted caller cancellation")
		}
		func() {
			defer func() {
				if recover() == nil {
					t.Error("panic swallowed or probe blocked")
				}
			}()
			_, _ = cb.Run(t.Context(), b, func(context.Context) (int, error) { panic("test") }, nil)
		}()
		if call(b, nil) != nil || b.State() != cb.Closed {
			t.Fatal("abandoned probe stuck")
		}
	})
}
