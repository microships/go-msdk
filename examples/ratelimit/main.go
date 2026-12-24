// Example of an application-owned policy loaded once from public engine settings.
package main

import (
	"fmt"
	"log"

	"github.com/microships/go-msdk/components/flow/ratelimit"
	"github.com/microships/go-msdk/configs"
	"github.com/microships/go-msdk/examples/internal/settings"
)

func main() {
	app, err := configs.Load("examples/users", "")
	if err != nil {
		log.Fatal(err)
	}
	readUser, err := ratelimit.New(settings.ReadUserLimit(app))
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
