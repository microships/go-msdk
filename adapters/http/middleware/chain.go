package middleware

import (
	"net/http"
	"slices"
)

// Chain wraps a handler in request order. Chain(a, b)(h) is a(b(h)).
// An empty chain returns the original handler.
func Chain(layers ...func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	layers = slices.Clone(layers)
	return func(next http.Handler) http.Handler {
		for i := len(layers) - 1; i >= 0; i-- {
			next = layers[i](next)
		}
		return next
	}
}
