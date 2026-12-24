package httpretry_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/microships/go-msdk/adapters/http/httpbreaker"
	"github.com/microships/go-msdk/adapters/http/httpretry"
	cb "github.com/microships/go-msdk/components/flow/circuitbreaker"
	"github.com/microships/go-msdk/components/flow/retry"
)

func TestRetryWithSharedBreaker(t *testing.T) {
	b, err := cb.New(cb.Policy{FailureThreshold: 2, Window: time.Minute, OpenFor: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	statuses := []int{503}
	breakerHTTP := httpbreaker.New(b, httpbreaker.Rule{Statuses: statuses})
	policy := retry.Policy{MaxRetries: 4, Backoff: func(uint32) time.Duration { return 0 }}
	retryHTTP := httpretry.New(policy, httpretry.Rule{Statuses: statuses})
	statuses[0] = 400 // Each adapter owns its status list.
	calls := 0
	send := func(ctx context.Context) (*http.Response, error) {
		if ctx != t.Context() {
			t.Fatal("lost caller context")
		}
		calls++
		return &http.Response{StatusCode: 503, Body: http.NoBody}, nil
	}
	read := retryHTTP(breakerHTTP(send))
	for range 2 {
		resp, err := read(t.Context())
		if resp != nil || !errors.Is(err, cb.ErrOpen) || calls != 2 {
			t.Fatalf("resp=%v err=%v calls=%d", resp, err, calls)
		}
	}
}
