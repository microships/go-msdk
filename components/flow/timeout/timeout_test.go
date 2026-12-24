package timeout_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/microships/go-msdk/components/flow/timeout"
)

func TestPolicy(t *testing.T) {
	for _, d := range []time.Duration{0, -time.Second} {
		if _, err := timeout.New(d); err == nil {
			t.Fatalf("accepted %s", d)
		}
	}
	p, err := timeout.New(time.Second)
	if err != nil || p.Duration() != time.Second {
		t.Fatal("invalid policy", err)
	}
}

func TestFreshBudgetAndCleanup(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _ := timeout.New(time.Second)
		for range 2 {
			var child context.Context
			value, err := timeout.Run(t.Context(), p, func(ctx context.Context) (int, error) {
				child = ctx
				time.Sleep(750 * time.Millisecond)
				return 42, nil
			})
			if value != 42 || err != nil {
				t.Fatalf("unexpected result %d, %v", value, err)
			}
			if !errors.Is(child.Err(), context.Canceled) || t.Context().Err() != nil {
				t.Fatal("child or parent lifetime")
			}
		}
		failure := errors.New("store unavailable")
		_, err := timeout.Run(t.Context(), p, func(context.Context) (int, error) { return 0, failure })
		if !errors.Is(err, failure) {
			t.Fatalf("lost operation error %v", err)
		}
	})
}

func TestEarlierDeadlineWins(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _ := timeout.New(time.Second)
		for _, parentLimit := range []time.Duration{100 * time.Millisecond, 2 * time.Second} {
			start := time.Now()
			parent, cancel := context.WithTimeout(t.Context(), parentLimit)
			value, err := timeout.Run(parent, p, func(ctx context.Context) (int, error) {
				<-ctx.Done()
				return 42, nil // Even a late success must be discarded.
			})
			if time.Since(start) != min(parentLimit, p.Duration()) || value != 0 || !errors.Is(err, context.DeadlineExceeded) {
				t.Fatalf("elapsed=%s value=%d error=%v", time.Since(start), value, err)
			}
			cancel()
		}
	})
}

func TestCallerCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _ := timeout.New(time.Minute)
		parent, cancel := context.WithCancel(t.Context())
		defer cancel()
		time.AfterFunc(100*time.Millisecond, cancel)
		_, err := timeout.Run(parent, p, func(ctx context.Context) (string, error) {
			<-ctx.Done()
			return "", ctx.Err()
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		_, err = timeout.Run(parent, p, func(context.Context) (string, error) {
			t.Fatal("started work after cancellation")
			return "", nil
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
	})
}
