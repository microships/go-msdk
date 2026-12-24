// Package configs loads an MSA 0.4.0 assembly for application factories.
// Load once at startup and share the resulting Ports across goroutines.
package configs

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Zone is one side of a microship's boundary.
type Zone string

const (
	Entry Zone = "entry"
	Exit  Zone = "exit"
)

// Config is one resolved release and environment. The host owns its lifetime.
type Config struct {
	Name, Version, Env string
	Entry, Exit        Ports
	variables          map[string]string
}

// Variable returns the literal public file setting, without process overrides.
func (c Config) Variable(name string) (string, bool) { v, ok := c.variables[name]; return v, ok }

// Ports is a read-only index of one zone.
type Ports struct{ byKey map[string]Port }

// Format prevents reflection over the private parameter maps.
func (p Ports) Format(s fmt.State, _ rune) { _, _ = fmt.Fprintf(s, "[%d ports]", p.Len()) }

func (p Ports) Len() int { return len(p.byKey) }

// Get returns a copy with read-only parameters. Missing keys return false.
func (p Ports) Get(key string) (Port, bool) { v, ok := p.byKey[key]; return v, ok }

// Port is identified by (Zone, Key). Contract names the required interface.
type Port struct {
	Zone          Zone
	Key, Contract string
	Adapter       Adapter
}

// Adapter describes the selection. Construction belongs to the application.
type Adapter struct {
	Name   string
	Params Params
}

// Params contains exactly the adapter's declared parameters. Accessors
// return false on absence or type mismatch. Text includes resolved secrets.
type Params struct{ values map[string]any }

func (p Params) Text(key string) (string, bool)   { v, ok := p.values[key].(string); return v, ok }
func (p Params) Integer(key string) (int64, bool) { v, ok := p.values[key].(int64); return v, ok }
func (p Params) Boolean(key string) (bool, bool)  { v, ok := p.values[key].(bool); return v, ok }
func (p Params) Float(key string) (float64, bool) { v, ok := p.values[key].(float64); return v, ok }

// Format keeps parameters out of ordinary fmt diagnostics.
func (p Params) Format(s fmt.State, _ rune) { _, _ = io.WriteString(s, "[redacted]") }

// Load reads root/.mship. An empty env selects MSA_ENV, manifest env, then local.
// References require explicit host authorization through LoadWithPolicy.
func Load(root, env string) (*Config, error) { return LoadWithPolicy(root, env, nil) }

// LoadPorts is a convenience for literal-only projects in the current directory.
// It performs a fresh load. For several factories share one Config instead.
func LoadPorts(zone Zone, env string) (Ports, error) {
	if zone != Entry && zone != Exit {
		return Ports{}, errors.New("invalid zone")
	}
	c, err := Load(".", env)
	if err != nil {
		return Ports{}, err
	}
	if zone == Entry {
		return c.Entry, nil
	}
	return c.Exit, nil
}

// LoadWithPolicy validates both zones before resolving any plug references.
// A nil policy denies every reference. Nothing is cached across calls.
func LoadWithPolicy(root, env string, allow func(Reference) bool) (*Config, error) {
	dir := filepath.Join(root, ".mship")
	for _, old := range []string{"configs", "env", "variables/prod.env", "config/entry/plugs/prod.toml", "config/exit/plugs/prod.toml"} {
		if _, err := os.Lstat(filepath.Join(dir, old)); !os.IsNotExist(err) {
			return nil, errors.New("mixed or inaccessible MSA layout")
		}
	}
	m, err := document(dir, "mship.toml")
	if err != nil {
		return nil, err
	}
	if err := validateManifest(m); err != nil {
		return nil, err
	}
	env = cmp.Or(env, os.Getenv("MSA_ENV"), m.text("env"), "local")
	if !validEnvironment(env) {
		return nil, errors.New("expected local, stage or production")
	}
	vars, err := settings(dir, "variables", env)
	if err != nil {
		return nil, err
	}
	c := &Config{Name: m.text("name"), Version: m.text("version"), Env: env, variables: vars}
	var refs []Reference
	for _, zone := range []Zone{Entry, Exit} {
		ports, err := bind(dir, zone, c, &refs)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", zone, err)
		}
		if zone == Entry {
			c.Entry = ports
		} else {
			c.Exit = ports
		}
	}
	if err := c.resolve(dir, refs, allow); err != nil {
		return nil, err
	}
	return c, nil
}

func validEnvironment(env string) bool {
	return env == "local" || env == "stage" || env == "production"
}

func validateManifest(m table) error {
	if !m.only("name", "version", "msa", "format", "commands", "env") ||
		!identifier.MatchString(m.text("name")) || strings.TrimSpace(m.text("version")) == "" ||
		m["msa"] != "0.4.0" || m["format"] != int64(3) || !m.optionalString("env") {
		return errors.New("invalid manifest or unsupported MSA edition/format")
	}
	if e := m.text("env"); e != "" && !validEnvironment(e) {
		return errors.New("invalid default environment")
	}
	commands, ok := m.optionalTable("commands")
	if !ok {
		return errors.New("invalid commands table")
	}
	for k, v := range commands {
		cmd, ok := v.(string)
		if !identifier.MatchString(k) || !ok || strings.ContainsRune(cmd, 0) {
			return errors.New("invalid command")
		}
	}
	return nil
}
