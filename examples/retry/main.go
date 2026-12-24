// Simulate a replay-safe read without sending requests.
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

	"github.com/microships/go-msdk/adapters/http/httpretry"
	"github.com/microships/go-msdk/components/flow/retry"
)

type settings struct {
	MaxRetries uint32 `json:"max_retries"`
	Backoff    string `json:"backoff"`
	Initial    uint32 `json:"initial_ms"`
	Cap        uint32 `json:"max_delay_ms"`
	Jitter     bool   `json:"jitter"`
	Statuses   []int  `json:"statuses"`
}

func main() {
	raw, err := os.ReadFile("examples/retry/policy.json")
	if err != nil {
		log.Fatal(err)
	}
	var cfg settings
	if err := json.Unmarshal(raw, &cfg); err != nil {
		log.Fatal(err)
	}
	if cfg.Initial == 0 || cfg.Initial > cfg.Cap {
		log.Fatal("expected 0 < initial_ms <= max_delay_ms")
	}
	for _, status := range cfg.Statuses {
		if status < 100 || status > 999 {
			log.Fatal("invalid HTTP status")
		}
	}
	initial, capDelay := time.Duration(cfg.Initial)*time.Millisecond, time.Duration(cfg.Cap)*time.Millisecond
	var backoff retry.Backoff
	switch cfg.Backoff {
	case "linear":
		backoff = retry.Linear(initial, capDelay)
	case "exponential":
		backoff = retry.Exponential(initial, capDelay)
	default:
		log.Fatal("unknown backoff")
	}
	if cfg.Jitter {
		backoff = retry.FullJitter(backoff)
	}
	policy := retry.Policy{MaxRetries: cfg.MaxRetries, Backoff: backoff}
	busy := errors.New("temporary transport failure")
	rule := httpretry.Rule{Statuses: cfg.Statuses, OnError: func(err error) bool { return errors.Is(err, busy) }}
	retryHTTP := httpretry.New(policy, rule)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	calls := 0
	send := retryHTTP(func(ctx context.Context) (*http.Response, error) {
		calls++
		if calls == 1 {
			fmt.Println("transport error")
			return nil, busy
		}
		status := http.StatusOK
		if calls == 2 {
			status = http.StatusServiceUnavailable
		}
		fmt.Println("HTTP", status)
		return &http.Response{StatusCode: status, Body: http.NoBody}, nil
	})
	response, err := send(ctx)
	if err != nil {
		log.Fatal(err)
	}
	defer response.Body.Close()
	fmt.Printf("calls=%d final=%d\n", calls, response.StatusCode)
}
