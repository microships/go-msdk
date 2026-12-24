package ratelimit_test

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/microships/go-msdk/components/flow/ratelimit"
)

//go:embed testdata/window.csv
var timeline string

func limiter(t *testing.T, limit int, window time.Duration, maxKeys int) *ratelimit.Limiter {
	t.Helper()
	l, err := ratelimit.New(ratelimit.Policy{Limit: limit, Window: window, MaxKeys: maxKeys})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func TestWindow(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := limiter(t, 5, 10*time.Second, 2)
		start := time.Now()
		for _, line := range strings.Split(strings.TrimSpace(timeline), "\n")[1:] {
			var sec, remaining, retry int
			var key, outcome string
			if _, err := fmt.Sscan(strings.ReplaceAll(line, ",", " "), &sec, &key, &outcome, &remaining, &retry); err != nil {
				t.Fatal(err)
			}
			time.Sleep(time.Duration(sec)*time.Second - time.Since(start))
			d, err := l.TryAcquire(key)
			if outcome == "capacity" && errors.Is(err, ratelimit.ErrCapacity) {
				continue
			}
			want := ratelimit.Decision{Allowed: outcome == "allow", Remaining: remaining, RetryAfter: time.Duration(retry) * time.Second}
			if err != nil || d != want || outcome == "capacity" {
				t.Fatalf("%s: got %+v, %v", line, d, err)
			}
		}
	})
}

func TestConcurrentAdmission(t *testing.T) {
	l := limiter(t, 17, time.Minute, 1)
	results := make(chan bool, 128)
	for range 128 {
		go func() {
			d, err := l.TryAcquire("one")
			if err != nil {
				t.Error(err)
			}
			results <- d.Allowed
		}()
	}
	count := 0
	for range 128 {
		if <-results {
			count++
		}
	}
	if count != 17 {
		t.Fatalf("admitted %d", count)
	}
}

func TestWaitRechecksAfterEachWake(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := limiter(t, 1, time.Second, 2)
		start := time.Now()
		if _, err := l.Wait(t.Context(), "a"); err != nil {
			t.Fatal(err)
		}
		done := make(chan time.Duration, 2)
		for range 2 {
			go func() {
				d, err := l.Wait(t.Context(), "a")
				if err != nil || !d.Allowed {
					t.Errorf("wait: %+v %v", d, err)
				}
				done <- time.Since(start)
			}()
		}
		synctest.Wait()
		if d, err := l.TryAcquire("b"); err != nil || !d.Allowed {
			t.Fatal("unrelated key blocked")
		}
		if a, b := <-done, <-done; a != time.Second || b != 2*time.Second {
			t.Fatalf("admitted at %v, %v", a, b)
		}
	})
}

func TestCancellationAndCapacity(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		l := limiter(t, 1, time.Second, 1)
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := l.Wait(ctx, "a"); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		if d, err := l.TryAcquire("a"); err != nil || !d.Allowed {
			t.Fatal("canceled request charged")
		}
		if _, err := l.Wait(t.Context(), "b"); !errors.Is(err, ratelimit.ErrCapacity) {
			t.Fatal(err)
		}
		ctx, cancel = context.WithTimeout(t.Context(), 200*time.Millisecond)
		defer cancel()
		if _, err := l.Wait(ctx, "a"); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatal(err)
		}
		time.Sleep(800 * time.Millisecond)
		if d, err := l.TryAcquire("b"); err != nil || !d.Allowed {
			t.Fatal("canceled wait reserved a ticket")
		}
	})
}

func TestPolicy(t *testing.T) {
	for _, p := range []ratelimit.Policy{
		{Limit: 0, Window: time.Second, MaxKeys: 1},
		{Limit: 1, Window: 0, MaxKeys: 1},
		{Limit: 1, Window: time.Second, MaxKeys: 0},
		{Limit: -1, Window: time.Second, MaxKeys: 1},
	} {
		if _, err := ratelimit.New(p); err == nil {
			t.Fatal("accepted invalid policy")
		}
	}
}

func TestIndependentPolicies(t *testing.T) {
	login := limiter(t, 1, time.Minute, 1)
	read := limiter(t, 3, time.Minute, 1)
	for attempt := 1; attempt <= 4; attempt++ {
		a, err := login.TryAcquire("user:42")
		if err != nil || a.Allowed != (attempt <= 1) {
			t.Fatalf("login attempt %d: %+v %v", attempt, a, err)
		}
		b, err := read.TryAcquire("user:42")
		if err != nil || b.Allowed != (attempt <= 3) {
			t.Fatalf("read attempt %d: %+v %v", attempt, b, err)
		}
	}
}
