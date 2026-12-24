package configs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Reference identifies an exact request for an external value. Compare all
// fields against a trusted allowlist. Variable excludes the leading dollar.
type Reference struct {
	Name, Version, Env             string
	Zone                           Zone
	Port, Adapter, Param, Variable string
	Secret                         bool
}

var variable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func settings(dir, source, env string) (map[string]string, error) {
	file := filepath.Join(source, env+".env")
	b, err := os.ReadFile(filepath.Join(dir, file))
	if source == "secrets" && os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil || !utf8.Valid(b) {
		return nil, fmt.Errorf("cannot read %s as UTF-8", file)
	}
	values := map[string]string{}
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSuffix(line, "\r")
		if strings.ContainsRune(line, 0) {
			return nil, fmt.Errorf("NUL in %s line %d", file, i+1)
		}
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		name, value, found := strings.Cut(line, "=")
		_, dup := values[name]
		if !found || !variable.MatchString(name) || dup || name == "MSA_ENV" {
			return nil, fmt.Errorf("invalid %s line %d", file, i+1)
		}
		values[name] = value
	}
	return values, nil
}

func (c *Config) resolve(dir string, refs []Reference, allow func(Reference) bool) error {
	classification := map[string]bool{}
	for _, r := range refs {
		if secret, seen := classification[r.Variable]; seen && secret != r.Secret {
			return errors.New("mixed public and private reference")
		}
		classification[r.Variable] = r.Secret
		if allow == nil || !allow(r) {
			return fmt.Errorf("%s.%s.%s: reference denied", r.Zone, r.Port, r.Param)
		}
	}
	var private map[string]string
	loaded := false
	cache := map[string]string{}
	for _, r := range refs {
		value, ok := cache[r.Variable]
		if !ok {
			value, ok = os.LookupEnv(r.Variable)
			if !ok && r.Secret {
				if !loaded {
					var err error
					private, err = settings(dir, "secrets", c.Env)
					if err != nil {
						return err
					}
					loaded = true
				}
				value = private[r.Variable]
			}
			if value == "" || !utf8.ValidString(value) {
				return fmt.Errorf("%s.%s.%s: missing or invalid input", r.Zone, r.Port, r.Param)
			}
			cache[r.Variable] = value
		}
		ports := c.Entry
		if r.Zone == Exit {
			ports = c.Exit
		}
		ports.byKey[r.Port].Adapter.Params.values[r.Param] = value
	}
	return nil
}
