// Package httpretry applies retry policies to caller-supplied HTTP operations.
package httpretry

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/microships/go-msdk/components/flow/retry"
)

// Rule is opt-in. Statuses apply to responses and OnError to transport errors.
type Rule struct {
	Statuses []int
	OnError  func(error) bool
}

// Send is a single outbound HTTP operation. The caller owns the final body.
type Send = func(context.Context) (*http.Response, error)

// New binds an HTTP rule at startup and returns reusable outbound middleware.
// Create a fresh request and body in send on every attempt. Only wrap replay-safe calls.
// Statuses are copied. Shared callbacks must be safe for concurrent calls.
func New(policy retry.Policy, rule Rule) func(Send) Send {
	rule.Statuses = slices.Clone(rule.Statuses)
	return func(send Send) Send {
		return func(ctx context.Context) (*http.Response, error) {
			return Do(ctx, policy, rule, send)
		}
	}
}

// Do calls send afresh per attempt. Supply only replay-safe operations and
// rebuild request bodies each time. Intermediate responses are closed before
// sleeping. The caller owns the final response, including an exhausted 5xx.
func Do(ctx context.Context, p retry.Policy, rule Rule, send func(context.Context) (*http.Response, error)) (*http.Response, error) {
	return retry.RunWhen(ctx, p, send, func(resp *http.Response, err error) retry.Decision {
		var delay time.Duration
		if err != nil {
			if rule.OnError == nil || !rule.OnError(err) {
				return retry.Decision{}
			}
		} else {
			if resp == nil || !slices.Contains(rule.Statuses, resp.StatusCode) {
				return retry.Decision{}
			}
			delay = retryAfter(resp.Header.Get("Retry-After"))
		}
		if resp != nil && resp.Body != nil {
			_ = resp.Body.Close()
		}
		return retry.Decision{Retry: true, MinDelay: delay}
	})
}

func retryAfter(raw string) time.Duration {
	value := strings.TrimSpace(raw)
	if value == "" {
		return 0
	}
	if date, err := http.ParseTime(value); err == nil {
		return max(0, time.Until(date))
	}
	for _, c := range value {
		if c < '0' || c > '9' {
			return 0
		}
	}
	seconds, err := strconv.ParseUint(value, 10, 64)
	const longest = time.Duration(1<<63 - 1)
	if err != nil || seconds > uint64(longest/time.Second) {
		return longest
	}
	return time.Duration(seconds) * time.Second
}
