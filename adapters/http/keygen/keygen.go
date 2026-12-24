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

// BySubject shares one budget across all devices of an authenticated caller.
func BySubject() *key.Generator[*http.Request] {
	return preset("subject")
}

// BySubjectAndDevice assigns one budget to each verified subject/device pair.
func BySubjectAndDevice() *key.Generator[*http.Request] {
	return preset("subject", "device_id")
}

// ByRemoteIP uses the direct peer from RemoteAddr, ignoring forwarding headers.
func ByRemoteIP() *key.Generator[*http.Request] {
	return preset("remote_ip")
}

func preset(names ...string) *key.Generator[*http.Request] {
	fields := make(key.KeySpec, len(names))
	for i, name := range names {
		fields[i] = key.Field{Name: name, Source: name}
	}
	generator, err := key.New(fields, Sources())
	if err != nil {
		panic(err) // Only fixed, built-in source names reach this helper.
	}
	return generator
}
