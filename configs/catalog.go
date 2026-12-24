package configs

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/pelletier/go-toml/v2"
)

var identifier = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]*$`)

// Keep keys case-sensitive and discard parser diagnostics that can contain input.
type table map[string]any

func document(dir, file string) (table, error) {
	b, err := os.ReadFile(filepath.Join(dir, file))
	if err != nil {
		return nil, fmt.Errorf("cannot read %s", file)
	}
	var doc map[string]any
	if !utf8.Valid(b) || toml.Unmarshal(b, &doc) != nil {
		return nil, fmt.Errorf("invalid TOML in %s", file)
	}
	return doc, nil
}

func (t table) text(k string) string { s, _ := t[k].(string); return s }

func (t table) only(keys ...string) bool {
	for k := range t {
		if !slices.Contains(keys, k) {
			return false
		}
	}
	return true
}

func (t table) optionalString(k string) bool { _, ok := t[k].(string); return t[k] == nil || ok }

func (t table) optionalTable(k string) (table, bool) {
	v, ok := t[k].(map[string]any)
	return v, ok || t[k] == nil
}

func inventory(dir, file string) (map[string]table, error) {
	doc, err := document(dir, file)
	if err != nil {
		return nil, err
	}
	out := map[string]table{}
	for key, v := range doc {
		row, ok := v.(map[string]any)
		if !identifier.MatchString(key) || !ok {
			return nil, fmt.Errorf("invalid table in %s", file)
		}
		out[key] = row
	}
	return out, nil
}

func names(v any) ([]string, bool) {
	list, ok := v.([]any)
	if !ok || len(list) == 0 {
		return nil, false
	}
	seen := map[string]bool{}
	var keys []string
	for _, value := range list {
		key, ok := value.(string)
		if !ok || !identifier.MatchString(key) || seen[key] {
			return nil, false
		}
		seen[key] = true
		keys = append(keys, key)
	}
	return keys, true
}

func (p table) validPort(zone Zone) bool {
	if !identifier.MatchString(p.text("contract")) || !p.optionalString("description") {
		return false
	}
	if zone == Exit {
		_, ok := names(p["operations"])
		return ok && p.only("contract", "description", "operations")
	}
	if !identifier.MatchString(p.text("transport")) {
		return false
	}
	if p["transport"] != "http" {
		return p.only("contract", "description", "transport")
	}
	return p.validHTTP()
}

var segment = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func (p table) validHTTP() bool {
	if !p.only("contract", "description", "transport", "path", "method", "open", "query", "body") {
		return false
	}
	method, path := p.text("method"), p.text("path")
	if method != "GET" && method != "POST" || !strings.HasPrefix(path, "/") {
		return false
	}
	if open, present := p["open"]; present {
		flag, ok := open.(bool)
		if !ok || flag && method != "GET" {
			return false
		}
	}
	var args []any
	if path != "/" {
		for _, s := range strings.Split(path[1:], "/") {
			if segment.MatchString(s) {
				continue
			}
			if !strings.HasPrefix(s, "{") || !strings.HasSuffix(s, "}") {
				return false
			}
			args = append(args, s[1:len(s)-1])
		}
	}
	for _, key := range []string{"query", "body"} {
		if v, ok := p[key]; ok {
			values, ok := v.([]any)
			if !ok || key == "body" && (method != "POST" || len(values) == 0) {
				return false
			}
			args = append(args, values...)
		}
	}
	_, ok := names(args)
	return len(args) == 0 || ok
}

func (a table) validAdapter(zone Zone, contracts map[string]bool) bool {
	if zone == Entry {
		if !a.only("implements", "params", "transport") || !identifier.MatchString(a.text("transport")) {
			return false
		}
	} else if !a.only("implements", "params") {
		return false
	}
	impl, ok := names(a["implements"])
	if !ok {
		return false
	}
	for _, contract := range impl {
		if !contracts[contract] {
			return false
		}
	}
	params, ok := a.optionalTable("params")
	if !ok || a["transport"] == "http" && params["origin"] != "string" {
		return false
	}
	for k, kind := range params {
		if !identifier.MatchString(k) || k == "adapter" {
			return false
		}
		switch kind {
		case "string", "secret", "integer", "boolean", "float":
		default:
			return false
		}
	}
	return true
}

func bind(root string, zone Zone, c *Config, refs *[]Reference) (Ports, error) {
	dir := filepath.Join(root, "config", string(zone))
	ports, err := inventory(dir, "ports.toml")
	if err != nil {
		return Ports{}, err
	}
	adapters, err := inventory(dir, "adapters.toml")
	if err != nil {
		return Ports{}, err
	}
	plugs, err := inventory(dir, "plugs/"+c.Env+".toml")
	if err != nil {
		return Ports{}, err
	}
	contracts := map[string]bool{}
	for key, p := range ports {
		if !p.validPort(zone) {
			return Ports{}, fmt.Errorf("%s: invalid port", key)
		}
		contracts[p.text("contract")] = true
	}
	for key, a := range adapters {
		if !a.validAdapter(zone, contracts) {
			return Ports{}, fmt.Errorf("%s: invalid adapter", key)
		}
	}
	out := Ports{byKey: map[string]Port{}}
	for key, p := range ports {
		plug, ok := plugs[key]
		if !ok {
			return Ports{}, fmt.Errorf("%s: missing plug", key)
		}
		name := plug.text("adapter")
		a := adapters[name]
		impl, _ := names(a["implements"])
		if !slices.Contains(impl, p.text("contract")) || p["transport"] != a["transport"] {
			return Ports{}, fmt.Errorf("%s: unknown or incompatible adapter", key)
		}
		schema, _ := a.optionalTable("params")
		if len(plug) != len(schema)+1 {
			return Ports{}, fmt.Errorf("%s: wrong parameter count", key)
		}
		delete(plug, "adapter")
		for param, kind := range schema {
			value, ref, ok := parameter(kind.(string), plug[param])
			if !ok {
				return Ports{}, fmt.Errorf("%s.%s: expected %s", key, param, kind)
			}
			if ref != "" {
				*refs = append(*refs, Reference{
					Name: c.Name, Version: c.Version, Env: c.Env, Zone: zone,
					Port: key, Adapter: name, Param: param, Variable: ref, Secret: kind == "secret",
				})
			}
			plug[param] = value
		}
		out.byKey[key] = Port{
			Zone: zone, Key: key, Contract: p.text("contract"),
			Adapter: Adapter{Name: name, Params: Params{values: plug}},
		}
	}
	if len(ports) != len(plugs) {
		return Ports{}, errors.New("undeclared plug")
	}
	return out, nil
}

func parameter(kind string, raw any) (value any, ref string, ok bool) {
	switch v := raw.(type) {
	case string:
		if strings.HasPrefix(v, "$$") {
			return v[1:], "", kind == "string"
		}
		if strings.HasPrefix(v, "$") {
			return nil, v[1:], (kind == "string" || kind == "secret") && variable.MatchString(v[1:])
		}
		return v, "", kind == "string"
	case int64:
		return v, "", kind == "integer"
	case float64:
		return v, "", kind == "float" && !math.IsNaN(v) && !math.IsInf(v, 0)
	case bool:
		return v, "", kind == "boolean"
	}
	return nil, "", false
}
