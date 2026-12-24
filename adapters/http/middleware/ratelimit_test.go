package middleware_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/microships/go-msdk/adapters/http/keygen"
	"github.com/microships/go-msdk/adapters/http/middleware"
	"github.com/microships/go-msdk/components/flow/ratelimit"
	"github.com/microships/go-msdk/components/key"
)

func TestHTTP(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		spec := key.KeySpec{{Name: "user", Source: "subject"}, {Name: "device", Source: "device_id"}}
		generator, err := key.New(spec, keygen.Sources())
		if err != nil {
			t.Fatal(err)
		}
		limiter, err := ratelimit.New(ratelimit.Policy{Limit: 1, Window: 1500 * time.Millisecond, MaxKeys: 3})
		if err != nil {
			t.Fatal(err)
		}
		calls := 0
		handler := middleware.RateLimit(limiter, generator)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls++
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != "payload" {
				t.Error("modified body")
			}
			w.WriteHeader(204)
		}))
		call := func(user, device string, status int) {
			t.Helper()
			req := httptest.NewRequest("POST", "/users?x=untrusted", strings.NewReader("payload"))
			req.Header.Set("X-User-ID", "other")
			req.Header.Set("X-Device-ID", "other")
			req = keygen.WithAttributes(req, keygen.Attributes{Subject: user, DeviceID: device})
			response := httptest.NewRecorder()
			handler.ServeHTTP(response, req)
			if response.Code != status {
				t.Fatalf("got %d want %d", response.Code, status)
			}
			if status != 204 && (response.Header().Get("Cache-Control") != "no-store" || response.Body.Len() != 0) {
				t.Fatal("unexpected rejection")
			}
			if status == 429 && response.Header().Get("Retry-After") != "2" {
				t.Fatal("retry delay")
			}
		}
		call("", "phone", 400)
		call("a", "", 400)
		call("a", "phone", 204)
		call("a", "phone", 429)
		call("a", "desktop", 204)
		call("b", "phone", 204)
		call("c", "phone", 503)
		time.Sleep(1500 * time.Millisecond)
		call("c", "phone", 204)
		if calls != 4 {
			t.Fatalf("forwarded %d", calls)
		}
	})
}

func TestHTTPSources(t *testing.T) {
	sources := keygen.Sources()
	sources["custom"] = func(_ *http.Request) (string, bool) { return "tenant", true }
	spec := key.KeySpec{{Name: "peer", Source: "remote_ip"}, {Name: "operation", Source: "route"}, {Name: "method", Source: "method"}, {Name: "org", Source: "custom"}}
	g, err := key.New(spec, sources)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest("GET", "/users/123?ignored=true", nil)
	req = keygen.WithAttributes(req, keygen.Attributes{Route: "readUser"})
	req.Header.Set("X-Forwarded-For", "192.0.2.2")
	req.RemoteAddr = "[::ffff:192.0.2.1]:5000"
	k, err := g.Generate(req)
	if err != nil || k.Encoded() != `["192.0.2.1","readUser","GET","tenant"]` {
		t.Fatal("wrong sources", err)
	}
	req.RemoteAddr = ""
	if _, err := g.Generate(req); err == nil {
		t.Fatal("untrusted fallback")
	}
}
