// Package httpbreaker classifies outbound HTTP calls for a circuit breaker.
package httpbreaker

import (
	"context"
	"net/http"
	"slices"

	"github.com/microships/go-msdk/components/flow/circuitbreaker"
)

// Rule selects status codes and transport errors that count as failures.
// Unselected 2xx and 3xx responses are healthy. Other outcomes are neutral.
type Rule struct {
	Statuses []int
	OnError  func(error) bool
}

func (r Rule) classify(response *http.Response, err error) circuitbreaker.Outcome {
	if err != nil {
		if r.OnError != nil && r.OnError(err) {
			return circuitbreaker.Failure
		}
		return circuitbreaker.Ignore
	}
	if response == nil {
		return circuitbreaker.Ignore
	}
	if slices.Contains(r.Statuses, response.StatusCode) {
		return circuitbreaker.Failure
	}
	if response.StatusCode >= 200 && response.StatusCode < 400 {
		return circuitbreaker.Success
	}
	return circuitbreaker.Ignore
}

// Send is a single outbound HTTP operation. The caller owns the final body.
type Send = func(context.Context) (*http.Response, error)

// New binds an HTTP rule at startup and returns reusable outbound middleware.
// All wrapped operations share the supplied breaker. Scope it to one dependency.
// Statuses are copied. Shared callbacks must be safe for concurrent calls.
func New(breaker *circuitbreaker.Breaker, rule Rule) func(Send) Send {
	rule.Statuses = slices.Clone(rule.Statuses)
	return func(send Send) Send {
		return func(ctx context.Context) (*http.Response, error) {
			return Do(ctx, breaker, rule, send)
		}
	}
}

// Do returns admitted responses untouched. The caller owns the response body.
// When blocked it returns nil and circuitbreaker.ErrOpen without invoking send.
func Do(ctx context.Context, b *circuitbreaker.Breaker, rule Rule, send func(context.Context) (*http.Response, error)) (*http.Response, error) {
	return circuitbreaker.RunWhen(ctx, b, send, rule.classify)
}
