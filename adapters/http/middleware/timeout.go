package middleware

import (
	"net/http"

	"github.com/microships/go-msdk/components/flow/timeout"
)

// Timeout gives each request a fresh deadline and returns HTTP 503 on expiry.
// The standard HTTP wrapper buffers the response. Use it for bounded,
// non-streaming handlers and pass r.Context() to downstream operations.
func Timeout(policy timeout.Policy) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.TimeoutHandler(next, policy.Duration(), "request timeout\n")
	}
}
