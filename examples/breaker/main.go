// Simulate calls to a single dependency without a network connection.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/microships/go-msdk/adapters/http/httpbreaker"
	cb "github.com/microships/go-msdk/components/flow/circuitbreaker"
)

type settings struct {
	Threshold int    `json:"failure_threshold"`
	WindowMS  uint32 `json:"window_ms"`
	OpenForMS uint32 `json:"open_for_ms"`
	Statuses  []int  `json:"statuses"`
}

func main() {
	raw, err := os.ReadFile("examples/breaker/policy.json")
	if err != nil {
		log.Fatal(err)
	}
	var cfg settings
	if err := json.Unmarshal(raw, &cfg); err != nil {
		log.Fatal(err)
	}
	for _, code := range cfg.Statuses {
		if code < 100 || code > 999 {
			log.Fatal("invalid HTTP status")
		}
	}
	p := cb.Policy{FailureThreshold: cfg.Threshold, Window: time.Duration(cfg.WindowMS) * time.Millisecond, OpenFor: time.Duration(cfg.OpenForMS) * time.Millisecond}
	b, err := cb.New(p)
	if err != nil {
		log.Fatal(err)
	}
	breakerHTTP := httpbreaker.New(b, httpbreaker.Rule{Statuses: cfg.Statuses})
	labels := []string{"closed", "open", "half-open"}
	for i, status := range []int{503, 400, 502, 200, 503, 200, 200} {
		if i == 4 || i == 6 {
			time.Sleep(p.OpenFor)
		}
		before := b.State()
		send := breakerHTTP(func(context.Context) (*http.Response, error) {
			return &http.Response{StatusCode: status, Body: http.NoBody}, nil
		})
		response, err := send(context.Background())
		if errors.Is(err, cb.ErrOpen) {
			fmt.Println(labels[before], "blocked")
			continue
		}
		if err != nil {
			log.Fatal(err)
		}
		response.Body.Close()
		fmt.Println(labels[before], response.StatusCode, "->", labels[b.State()])
	}
}
