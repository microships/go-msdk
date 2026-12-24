// Demonstrate application-owned construction without opening a database.
package main

import (
	"errors"
	"fmt"
	"log"

	"github.com/microships/go-msdk/configs"
)

// The real application would return its UserStore interface here.
type storePlan struct {
	driver string
	path   string
}

func userStore(exits configs.Ports) (storePlan, error) {
	port, ok := exits.Get("userStore")
	if !ok || port.Contract != "UserStore" {
		return storePlan{}, errors.New("expected exit.userStore implementing UserStore")
	}
	switch port.Adapter.Name {
	case "memory":
		return storePlan{driver: "memory"}, nil
	case "sqlite":
		path, ok := port.Adapter.Params.Text("path")
		if !ok || path == "" {
			return storePlan{}, errors.New("sqlite requires a path")
		}
		return storePlan{driver: "sqlite", path: path}, nil
	default:
		return storePlan{}, errors.New("unsupported userStore adapter")
	}
}

func main() {
	app, err := configs.Load("examples/users", "")
	if err != nil {
		log.Fatal(err)
	}
	store, err := userStore(app.Exit)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("%s / exit.userStore -> %s\n", app.Env, store.driver)
}
