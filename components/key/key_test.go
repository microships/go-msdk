package key_test

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"github.com/microships/go-msdk/components/key"
	"strings"
	"sync"
	"testing"
)

//go:embed testdata/vectors.json
var vectors []byte

func TestEncoding(t *testing.T) {
	var cases []struct {
		Input    [2]string
		Expected string
	}
	if err := json.Unmarshal(vectors, &cases); err != nil {
		t.Fatal(err)
	}
	spec := key.KeySpec{{Name: "user", Source: "second"}, {Name: "operation", Source: "first"}}
	sources := map[string]key.Extractor[[2]string]{
		"first":  func(v [2]string) (string, bool) { return v[0], true },
		"second": func(v [2]string) (string, bool) { return v[1], true },
	}
	gen, err := key.New(spec, sources)
	if err != nil {
		t.Fatal(err)
	}
	clear(sources)
	spec[0] = key.Field{}
	var wg sync.WaitGroup
	for _, tc := range cases {
		wg.Go(func() {
			k, err := gen.Generate(tc.Input)
			if err != nil || k.Encoded() != tc.Expected {
				t.Errorf("unexpected encoding %q, %v", k.Encoded(), err)
			}
			if fmt.Sprintf("%#v", k) != "[redacted key]" {
				t.Error("unredacted key")
			}
		})
	}
	wg.Wait()
}

func TestRejectInvalid(t *testing.T) {
	sources := map[string]key.Extractor[string]{"input": func(s string) (string, bool) { return s, true }}
	f := key.Field{Name: "user", Source: "input"}
	for _, spec := range []key.KeySpec{nil, {f, f}, {{Name: "x", Source: "unknown"}}, {{Source: "input"}}} {
		if _, err := key.New(spec, sources); err == nil {
			t.Fatal("accepted invalid spec")
		}
	}
	gen, err := key.New(key.KeySpec{f}, sources)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"", "\xff", strings.Repeat("a", key.MaxBytes-3), strings.Repeat("<", 1000)} {
		if _, err := gen.Generate(v); err == nil {
			t.Fatal("accepted invalid value")
		}
	}
	if _, err := gen.Generate(strings.Repeat("a", key.MaxBytes-4)); err != nil {
		t.Fatal(err)
	}
}
