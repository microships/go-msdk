// Example of an application-owned policy loaded once from public engine settings.
package main

import (
	"fmt"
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

func main() {
	app, err := configs.Load("examples/users", "")
	if err != nil {
		log.Fatal(err)
	}
	ms := setting(app, "READ_USER_WINDOW_MS")
	if int64(ms) > int64((1<<63-1)/time.Millisecond) {
		log.Fatal("READ_USER_WINDOW_MS out of range")
	}
	readUser, err := ratelimit.New(ratelimit.Policy{
		Limit:   setting(app, "READ_USER_LIMIT"),
		Window:  time.Duration(ms) * time.Millisecond,
		MaxKeys: setting(app, "READ_USER_MAX_KEYS"),
	})
	if err != nil {
		log.Fatal(err)
	}

	// Derive a key from the authenticated caller on each request.
	for _, key := range []string{"user:42", "user:42", "user:42", "user:7"} {
		decision, err := readUser.TryAcquire(key)
		if err != nil {
			log.Fatal(err)
		}
		fmt.Printf("%s allowed=%t remaining=%d\n", key, decision.Allowed, decision.Remaining)
	}
}
