// Package keygen provides HTTP extractors for components/key.
package keygen

import (
	"context"
	"net/http"
	"net/netip"

	"github.com/microships/go-msdk/components/key"
)

// Attributes are supplied by trusted authentication and routing code.
// Route should be an operation name or template, never a raw URL.
type Attributes struct {
	Subject  string
	DeviceID string
	Route    string
}

type contextKey struct{}

// WithAttributes returns a request with the complete trusted attributes.
func WithAttributes(r *http.Request, a Attributes) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), contextKey{}, a))
}

// Sources returns a fresh registry. Add application-specific extractors
// before compiling the generator. No forwarding or identity headers are read.
func Sources() map[string]key.Extractor[*http.Request] {
	return map[string]key.Extractor[*http.Request]{
		"method": func(r *http.Request) (string, bool) { return r.Method, true },
		"remote_ip": func(r *http.Request) (string, bool) {
			addr, err := netip.ParseAddrPort(r.RemoteAddr)
			if err != nil {
				return "", false
			}
			return addr.Addr().Unmap().WithZone("").String(), true
		},
		"subject":   attribute(func(a Attributes) string { return a.Subject }),
		"route":     attribute(func(a Attributes) string { return a.Route }),
		"device_id": attribute(func(a Attributes) string { return a.DeviceID }),
	}
}

func attribute(read func(Attributes) string) key.Extractor[*http.Request] {
	return func(r *http.Request) (string, bool) {
		attrs, ok := r.Context().Value(contextKey{}).(Attributes)
		return read(attrs), ok
	}
}
