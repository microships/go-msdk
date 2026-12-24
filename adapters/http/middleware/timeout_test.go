package middleware_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/synctest"
	"time"

	"github.com/microships/go-msdk/adapters/http/middleware"
	"github.com/microships/go-msdk/components/flow/timeout"
)

func TestTimeout(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		p, _ := timeout.New(time.Second)
		wrap := middleware.Timeout(p)
		request := httptest.NewRequest("GET", "/", nil)
		fast := wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Result", "ok")
			w.WriteHeader(201)
			_, _ = w.Write([]byte("created"))
		}))
		ok := httptest.NewRecorder()
		fast.ServeHTTP(ok, request)
		if ok.Code != 201 || ok.Body.String() != "created" || ok.Header().Get("X-Result") != "ok" {
			t.Fatal("modified response")
		}

		done := make(chan error, 1)
		slow := wrap(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("X-Result", "partial")
			_, _ = w.Write([]byte("partial"))
			<-r.Context().Done()
			if !errors.Is(r.Context().Err(), context.DeadlineExceeded) {
				t.Error("missing deadline")
			}
			time.Sleep(time.Second)
			_, err := w.Write([]byte("late"))
			done <- err
		}))
		start := time.Now()
		response := httptest.NewRecorder()
		slow.ServeHTTP(response, request)
		if time.Since(start) != time.Second || response.Code != 503 || response.Header().Get("X-Result") != "" || response.Body.String() != "request timeout\n" {
			t.Fatal("timeout leaked a partial response")
		}
		if !errors.Is(<-done, http.ErrHandlerTimeout) {
			t.Fatal("late write succeeded")
		}
	})
}
