// Package middleware adapts flow policies to net/http.
package middleware

import (
	"net/http"
	"strconv"
	"time"

	"github.com/microships/go-msdk/components/flow/ratelimit"
	"github.com/microships/go-msdk/components/key"
)

// RateLimit enforces one shared policy after trusted request attributes are set.
// It rejects immediately and never waits or reads the request body.
func RateLimit(limiter *ratelimit.Limiter, generator key.KeyGenerator[*http.Request]) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			k, err := generator.Generate(r)
			if err != nil || k.Encoded() == "" {
				reject(w, http.StatusBadRequest)
				return
			}
			d, err := limiter.TryAcquire(k.Encoded())
			if err != nil {
				reject(w, http.StatusServiceUnavailable)
				return
			}
			if !d.Allowed {
				seconds := 1 + (d.RetryAfter-1)/time.Second
				w.Header().Set("Retry-After", strconv.FormatInt(int64(seconds), 10))
				reject(w, http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func reject(w http.ResponseWriter, status int) {
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
}
