// Package key compiles ordered fields into reusable, transport-independent key generators.
package key

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"unicode/utf8"
)

// MaxBytes bounds the encoded key retained by a consumer.
const MaxBytes = 4096

// Field gives a semantic name to a registered extractor.
type Field struct {
	Name   string `json:"name" toml:"name"`
	Source string `json:"source" toml:"source"`
}

// KeySpec fixes the order of the values. Use one spec per limiter.
type KeySpec []Field

// Key is comparable. Encoded exposes its compact JSON array to a consumer.
type Key struct{ encoded string }

func (k Key) Encoded() string            { return k.encoded }
func (k Key) Format(s fmt.State, _ rune) { _, _ = io.WriteString(s, "[redacted key]") }

// Extractor must be safe to call concurrently when sharing a generator.
type Extractor[T any] func(T) (string, bool)
type KeyGenerator[T any] interface{ Generate(T) (Key, error) }

type binding[T any] struct {
	name    string
	extract Extractor[T]
}

// Generator retains only the compiled bindings. It never stores request values.
type Generator[T any] struct{ fields []binding[T] }

// New validates the specification and snapshots the selected extractors.
func New[T any](spec KeySpec, sources map[string]Extractor[T]) (*Generator[T], error) {
	if len(spec) == 0 {
		return nil, errors.New("key: empty specification")
	}
	fields := make([]binding[T], 0, len(spec))
	seen := make(map[string]bool, len(spec))
	for i, f := range spec {
		if f.Name == "" || seen[f.Name] || f.Source == "" || sources[f.Source] == nil {
			return nil, fmt.Errorf("key: duplicate, empty or unknown field at index %d", i)
		}
		seen[f.Name] = true
		fields = append(fields, binding[T]{name: f.Name, extract: sources[f.Source]})
	}
	return &Generator[T]{fields}, nil
}

// Generate returns ordered values. Missing or malformed inputs never fall back
// to a shared key. Check the error before using the result.
func (g *Generator[T]) Generate(input T) (Key, error) {
	if g == nil || len(g.fields) == 0 {
		return Key{}, errors.New("key: empty specification")
	}
	values := make([]string, 0, len(g.fields))
	size := 0
	for _, f := range g.fields {
		v, ok := f.extract(input)
		if !ok || v == "" || !utf8.ValidString(v) {
			return Key{}, fmt.Errorf("key: missing or invalid %q", f.name)
		}
		if len(v) > MaxBytes-size {
			return Key{}, errors.New("key: too long")
		}
		size += len(v)
		values = append(values, v)
	}
	data, err := json.Marshal(values)
	if err != nil || len(data) > MaxBytes {
		return Key{}, errors.New("key: invalid encoded size")
	}
	return Key{encoded: string(data)}, nil
}
