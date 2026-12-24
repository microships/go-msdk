package httpretry_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/microships/go-msdk/adapters/http/httpretry"
	"github.com/microships/go-msdk/components/flow/retry"
)

type body struct {
	io.Reader
	closed bool
}

func (b *body) Close() error { b.closed = true; return nil }

func TestStatusAndTransport(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		transient := errors.New("transient")
		p := retry.Policy{MaxRetries: 3, Backoff: retry.Linear(100*time.Millisecond, time.Second)}
		rule := httpretry.Rule{Statuses: []int{429, 503}, OnError: func(err error) bool { return err == transient }}
		start := time.Now()
		var previous *body
		calls := 0
		resp, err := httpretry.Do(t.Context(), p, rule, func(ctx context.Context) (*http.Response, error) {
			calls++
			if calls == 1 {
				return nil, transient
			}
			if previous != nil && !previous.closed {
				t.Fatal("previous response still open")
			}
			previous = &body{Reader: strings.NewReader("result")}
			r := &http.Response{Body: previous, Header: make(http.Header)}
			switch calls {
			case 2:
				r.StatusCode = 429
				r.Header.Set("Retry-After", "2")
			case 3:
				r.StatusCode = 503
				r.Header.Set("Retry-After", "invalid")
			default:
				r.StatusCode = 200
			}
			return r, nil
		})
		if err != nil || resp.StatusCode != 200 || calls != 4 || time.Since(start) != 2400*time.Millisecond || previous.closed {
			t.Fatalf("calls %d elapsed %s err %v", calls, time.Since(start), err)
		}
		resp.Body.Close()
	})
}

func TestFinalResponseAndNoImplicitRetries(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p := retry.Policy{MaxRetries: 1, Backoff: retry.Linear(time.Second, time.Second)}
		rule := httpretry.Rule{Statuses: []int{503}}
		for _, code := range []int{400, 503} {
			n := 0
			start := time.Now()
			var last *body
			r, err := httpretry.Do(t.Context(), p, rule, func(context.Context) (*http.Response, error) {
				n++
				last = &body{Reader: strings.NewReader("last")}
				h := make(http.Header)
				h.Set("Retry-After", start.UTC().Add(3*time.Second).Format(http.TimeFormat))
				return &http.Response{StatusCode: code, Header: h, Body: last}, nil
			})
			if err != nil || r.StatusCode != code || last.closed {
				t.Fatal("lost final response")
			}
			data, _ := io.ReadAll(r.Body)
			r.Body.Close()
			if string(data) != "last" {
				t.Fatal("unreadable final body")
			}
			if code == 400 && (n != 1 || time.Since(start) != 0) {
				t.Fatal("retried unselected status")
			}
			if code == 503 && (n != 2 || time.Since(start) != 3*time.Second) {
				t.Fatal("wrong HTTP date or exhaustion")
			}
		}
		calls := 0
		_, _ = httpretry.Do(t.Context(), p, rule, func(context.Context) (*http.Response, error) { calls++; return nil, errors.New("permanent") })
		if calls != 1 {
			t.Fatal("retried unselected error")
		}
	})
}
