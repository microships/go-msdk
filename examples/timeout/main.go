// Apply one configured policy to two independent calls.
package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"strconv"
	"time"

	"github.com/microships/go-msdk/components/flow/timeout"
	"github.com/microships/go-msdk/configs"
)

func main() {
	app, err := configs.Load("examples/users", "")
	if err != nil {
		log.Fatal(err)
	}
	raw, ok := os.LookupEnv("READ_USER_TIMEOUT_MS")
	if !ok {
		raw, _ = app.Variable("READ_USER_TIMEOUT_MS")
	}
	ms, err := strconv.ParseUint(raw, 10, 32)
	if err != nil {
		log.Fatal("invalid READ_USER_TIMEOUT_MS")
	}
	policy, err := timeout.New(time.Duration(ms) * time.Millisecond)
	if err != nil {
		log.Fatal(err)
	}

	for _, delay := range []time.Duration{10 * time.Millisecond, 300 * time.Millisecond} {
		result, err := timeout.Run(context.Background(), policy, func(ctx context.Context) (string, error) {
			// A real adapter would pass ctx to its database or HTTP client.
			select {
			case <-time.After(delay):
				return "ok", nil
			case <-ctx.Done():
				return "", ctx.Err()
			}
		})
		if errors.Is(err, context.DeadlineExceeded) {
			result = "timeout"
		} else if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("work=%dms budget=%dms %s\n", delay.Milliseconds(), ms, result)
	}
}
