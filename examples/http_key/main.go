// Exercise an HTTP policy without starting a server.
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"time"

	"github.com/microships/go-msdk/adapters/http/keygen"
	"github.com/microships/go-msdk/adapters/http/middleware"
	"github.com/microships/go-msdk/components/flow/ratelimit"
	"github.com/microships/go-msdk/components/key"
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
	limiter, err := ratelimit.New(ratelimit.Policy{Limit: 1, Window: time.Minute, MaxKeys: 100})
	if err != nil {
		log.Fatal(err)
	}
	handler := middleware.RateLimit(limiter, generator)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	for _, device := range []string{"phone", "phone", "desktop"} {
		// Simulate attributes supplied by authentication and routing middleware.
		r := httptest.NewRequest("GET", "/users/me", nil)
		r = keygen.WithAttributes(r, keygen.Attributes{Subject: "42", DeviceID: device, Route: "readUser"})
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, r)
		fmt.Println(device, w.Code)
	}
}
