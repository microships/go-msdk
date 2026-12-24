// Package settings translates example application variables into flow policies.
package settings

import (
	"log"
	"os"
	"strconv"
	"time"

	"github.com/microships/go-msdk/components/flow/ratelimit"
	"github.com/microships/go-msdk/configs"
)

func setting(app *configs.Config, name string) int {
	raw, ok := os.LookupEnv(name)
	if !ok {
		raw, _ = app.Variable(name)
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n <= 0 {
		log.Fatalf("%s must be a positive integer", name)
	}
	return n
}

// ReadUserLimit loads the example's admission budget at startup.
func ReadUserLimit(app *configs.Config) ratelimit.Policy {
	return ratelimit.Policy{
		Limit:   setting(app, "READ_USER_LIMIT"),
		Window:  milliseconds(app, "READ_USER_WINDOW_MS"),
		MaxKeys: setting(app, "READ_USER_MAX_KEYS"),
	}
}

// ReadUserTimeout loads the example's per-request time budget.
func ReadUserTimeout(app *configs.Config) time.Duration {
	return milliseconds(app, "READ_USER_TIMEOUT_MS")
}

func milliseconds(app *configs.Config, name string) time.Duration {
	ms := setting(app, name)
	if int64(ms) > int64((1<<63-1)/time.Millisecond) {
		log.Fatalf("%s out of range", name)
	}
	return time.Duration(ms) * time.Millisecond
}
