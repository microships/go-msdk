// Exercise an HTTP policy without starting a server.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"

	"github.com/microships/go-msdk/adapters/http/keygen"
	"github.com/microships/go-msdk/adapters/http/middleware"
	"github.com/microships/go-msdk/components/flow/ratelimit"
	"github.com/microships/go-msdk/components/flow/timeout"
	"github.com/microships/go-msdk/components/key"
	"github.com/microships/go-msdk/configs"
	"github.com/microships/go-msdk/examples/internal/settings"
)

func main() {
	raw, err := os.ReadFile("examples/http_key/key.json")
	if err != nil {
		log.Fatal(err)
	}
	var spec key.KeySpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		log.Fatal(err)
	}
	generator, err := key.New(spec, keygen.Sources())
	if err != nil {
		log.Fatal(err)
	}
	app, err := configs.Load("examples/users", "")
	if err != nil {
		log.Fatal(err)
	}
	limiter, err := ratelimit.New(settings.ReadUserLimit(app))
	if err != nil {
		log.Fatal(err)
	}
	budget, err := timeout.New(settings.ReadUserTimeout(app))
	if err != nil {
		log.Fatal(err)
	}

	limit := middleware.RateLimit(limiter, generator)
	deadline := middleware.Timeout(budget)
	protect := middleware.Chain(limit, deadline)
	readUser := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux := http.NewServeMux()
	mux.Handle("GET /users/{id}", protect(readUser))
	for _, device := range []string{"phone", "phone", "phone", "desktop"} {
		// Simulate attributes supplied by authentication and routing middleware.
		r := httptest.NewRequest("GET", "/users/me", nil)
		r = keygen.WithAttributes(r, keygen.Attributes{Subject: "42", DeviceID: device, Route: "readUser"})
		w := httptest.NewRecorder()
		mux.ServeHTTP(w, r)
		fmt.Println(device, w.Code)
	}
}
