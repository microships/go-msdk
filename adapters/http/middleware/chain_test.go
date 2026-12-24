package middleware_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/microships/go-msdk/adapters/http/keygen"
	"github.com/microships/go-msdk/adapters/http/middleware"
	"github.com/microships/go-msdk/components/flow/ratelimit"
	"github.com/microships/go-msdk/components/flow/timeout"
	"github.com/microships/go-msdk/components/key"
)

func TestSharedHTTPChain(t *testing.T) {
	limiter, err := ratelimit.New(ratelimit.Policy{Limit: 1, Window: time.Minute, MaxKeys: 10})
	if err != nil {
		t.Fatal(err)
	}
	budget, err := timeout.New(time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	authenticate := func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, ok := r.Context().Deadline(); ok {
				t.Error("timeout ran before authentication")
			}
			next.ServeHTTP(w, keygen.WithAttributes(r, keygen.Attributes{Subject: "42"}))
		})
	}
	protect := middleware.Chain(authenticate, middleware.RateLimit(limiter, keygen.BySubject()), middleware.Timeout(budget))
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, ok := r.Context().Deadline(); !ok {
			t.Error("missing timeout")
		}
		w.WriteHeader(204)
	})
	mux := http.NewServeMux()
	mux.Handle("GET /a", protect(handler))
	mux.Handle("GET /b", protect(handler))
	for _, test := range []struct {
		path string
		want int
	}{{"/a", 204}, {"/b", 429}} {
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, httptest.NewRequest("GET", test.path, nil))
		if w.Code != test.want {
			t.Fatalf("%s: got %d, want %d", test.path, w.Code, test.want)
		}
	}
}

func TestKeyPresets(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.Header.Set("X-User-ID", "untrusted")
	if _, err := keygen.BySubject().Generate(r); err == nil {
		t.Fatal("missing verified identity")
	}
	r = keygen.WithAttributes(r, keygen.Attributes{Subject: "42", DeviceID: "phone"})
	r.RemoteAddr = "192.0.2.7:1234"
	for want, g := range map[string]*key.Generator[*http.Request]{
		`["42"]`:         keygen.BySubject(),
		`["42","phone"]`: keygen.BySubjectAndDevice(),
		`["192.0.2.7"]`:  keygen.ByRemoteIP(),
	} {
		got, err := g.Generate(r)
		if err != nil || got.Encoded() != want {
			t.Errorf("got %q, %v, want %q", got.Encoded(), err, want)
		}
	}
}
