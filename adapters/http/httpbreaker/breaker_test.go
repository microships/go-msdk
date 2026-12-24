package httpbreaker_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/microships/go-msdk/adapters/http/httpbreaker"
	cb "github.com/microships/go-msdk/components/flow/circuitbreaker"
	"github.com/microships/go-msdk/components/flow/retry"
)

func TestClassification(t *testing.T) {
	b, err := cb.New(cb.Policy{FailureThreshold: 2, Window: time.Minute, OpenFor: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	selected := errors.New("connection failure")
	rule := httpbreaker.Rule{Statuses: []int{503}, OnError: func(e error) bool { return e == selected }}
	calls := 0
	send := func(status int, failure error) (*http.Response, error) {
		return httpbreaker.Do(t.Context(), b, rule, func(context.Context) (*http.Response, error) {
			calls++
			if failure != nil {
				return nil, failure
			}
			return &http.Response{StatusCode: status, Body: http.NoBody}, nil
		})
	}
	send(400, nil)
	send(500, nil)
	send(0, errors.New("other"))
	if _, err := send(0, selected); err != selected || b.State() != cb.Closed {
		t.Fatal("wrong failure count")
	}
	r, err := send(503, nil)
	if err != nil || r.StatusCode != 503 || b.State() != cb.Open {
		t.Fatal("lost response or did not trip")
	}
	r.Body.Close()
	p := retry.Policy{MaxRetries: 3, Backoff: retry.Linear(1, 1)}
	attempts := 0
	_, err = retry.Run(t.Context(), p, func(context.Context) (*http.Response, error) {
		attempts++
		return send(200, nil)
	}, func(err error) bool { return !errors.Is(err, cb.ErrOpen) })
	if !errors.Is(err, cb.ErrOpen) || calls != 5 || attempts != 1 {
		t.Fatalf("blocked operation retried: %d/%d %v", calls, attempts, err)
	}
}
