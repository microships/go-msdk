package retry_test

import (
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"github.com/microships/go-msdk/components/flow/retry"
	"github.com/microships/go-msdk/components/flow/timeout"
)

func TestBackoffs(t *testing.T) {
	const ms = time.Millisecond
	linear := retry.Linear(100*ms, 550*ms)
	exp := retry.Exponential(100*ms, 550*ms)
	for i, values := range [][2]time.Duration{{0, 0}, {100, 100}, {200, 200}, {300, 400}, {400, 550}, {500, 550}, {550, 550}} {
		n := uint32(i)
		if linear(n) != values[0]*ms || exp(n) != values[1]*ms {
			t.Fatalf("index %d: %v, %v", n, linear(n), exp(n))
		}
	}
	const longest = time.Duration(1<<63 - 1)
	for _, base := range []retry.Backoff{retry.Exponential(1, longest), retry.Linear(longest/2, longest)} {
		if base(^uint32(0)) != longest {
			t.Fatal("overflow")
		}
		jitter := retry.FullJitter(base)
		if jitter(0) != 0 {
			t.Fatal("expected zero")
		}
		for n := uint32(1); n <= 100; n++ {
			if d := jitter(n); d < 0 || d >= base(n) {
				t.Fatalf("jitter outside bound: %v", d)
			}
		}
	}
}

func TestRetryOnlySelectedErrors(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		temporary := errors.New("temporary")
		permanent := errors.New("permanent")
		accepts := func(err error) bool { return errors.Is(err, temporary) }
		p := retry.Policy{MaxRetries: 3, Backoff: retry.Exponential(100*time.Millisecond, time.Second)}
		for _, tc := range []struct {
			errors  []error
			want    error
			elapsed time.Duration
		}{
			{[]error{nil}, nil, 0},
			{[]error{temporary, temporary, nil}, nil, 300 * time.Millisecond},
			{[]error{temporary, permanent}, permanent, 100 * time.Millisecond},
			{[]error{temporary, temporary, temporary, temporary}, temporary, 700 * time.Millisecond},
		} {
			start := time.Now()
			count := 0
			v, err := retry.Run(t.Context(), p, func(context.Context) (int, error) {
				count++
				return count, tc.errors[count-1]
			}, accepts)
			if v != len(tc.errors) || err != tc.want || time.Since(start) != tc.elapsed {
				t.Fatalf("calls %d, err %v, elapsed %s", v, err, time.Since(start))
			}
		}
	})
}

func TestCustomAndZeroRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		count := 0
		work := func(context.Context) (int, error) { count++; return count, errors.New("retry") }
		always := func(error) bool { return true }
		_, _ = retry.Run(t.Context(), retry.Policy{}, work, always)
		if count != 1 {
			t.Fatal("unexpected retry")
		}
		_, err := retry.Run(t.Context(), retry.Policy{MaxRetries: 1}, work, always)
		if err == nil || count != 1 {
			t.Fatal("missing backoff accepted")
		}
		start := time.Now()
		policy := retry.Policy{MaxRetries: 2, Backoff: func(n uint32) time.Duration { return time.Duration(n*n) * time.Second }}
		_, _ = retry.Run(t.Context(), policy, work, always)
		if count != 4 || time.Since(start) != 5*time.Second {
			t.Fatal("wrong custom delay")
		}
	})
}

func TestCancelDuringBackoff(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := retry.Policy{MaxRetries: 3, Backoff: retry.Linear(time.Second, time.Minute)}
		budget, _ := timeout.New(200 * time.Millisecond)
		ctx, cancel := budget.Context(t.Context())
		defer cancel()
		calls := 0
		start := time.Now()
		for range 2 {
			_, err := retry.Run(ctx, p, func(context.Context) (int, error) { calls++; return 0, errors.New("busy") }, func(error) bool { return true })
			if !errors.Is(err, context.DeadlineExceeded) || calls != 1 || time.Since(start) != budget.Duration() {
				t.Fatalf("cancel %d %v", calls, err)
			}
		}
	})
}
