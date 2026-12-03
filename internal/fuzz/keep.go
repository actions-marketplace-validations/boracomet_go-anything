package fuzz

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// secretNameParts mark an environment variable as a secret by its name, and minSecretChars is
// the shortest value taken for one: a shorter one is too likely an ordinary word.
var secretNameParts = []string{"SECRET", "TOKEN", "PASSWORD", "PASSWD", "PASSPHRASE", "CREDENTIAL", "API_KEY", "PRIVATE_KEY"}

const minSecretChars = 8

func lineHolds(line, value string) bool {
	var in func(v jsonv.Value) bool
	in = func(v jsonv.Value) bool {
		switch v.Kind() {
		case jsonv.String:
			return strings.Contains(v.Str(), value)
		case jsonv.Array:
			for _, x := range v.Items() {
				if in(x) {
					return true
				}
			}
		case jsonv.Object:
			for _, m := range v.Members() {
				if strings.Contains(m.Key, value) || in(m.Value) {
					return true
				}
			}
		}
		return false
	}
	v, err := jsonv.Parse([]byte(line))
	if err != nil {
		return strings.Contains(line, value)
	}
	return in(v)
}

// Secret is an environment variable with a secret-looking name whose value a kept case holds.
type Secret struct {
	Name      string
	Functions []string
}

// recordedSecrets lists the secret-looking variables whose value appears in the cases, with the
// functions whose cases hold it. Only names come back, never values.
func recordedSecrets(cases string, environ []string) []Secret {
	var found []Secret
	for _, kv := range environ {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || len([]rune(value)) < minSecretChars {
			continue
		}
		upper := strings.ToUpper(name)
		secret := false
		for _, part := range secretNameParts {
			secret = secret || strings.Contains(upper, part)
		}
		if !secret {
			continue
		}
		var fns []string
		for _, line := range strings.Split(cases, "\n") {
			if line == "" || !lineHolds(line, value) {
				continue
			}
			fn := "?"
			if c, err := core.ParseCase([]byte(line)); err == nil {
				fn = c.Name() // a class scenario is named by its class
			}
			if !contains(fns, fn) {
				fns = append(fns, fn)
			}
		}
		if len(fns) > 0 {
			found = append(found, Secret{name, fns})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Name < found[j].Name })
	return found
}

// appendKept adds the kept cases after the recording's lines, which stay as they are (that is
// what lets `gate` accept the file: its recorded lines are not altered, only added to). It
// refuses, before writing, a case that holds the value of a secret-looking environment
// variable: cases.jsonl is meant to be committed.
func appendKept(moduleDir, keep string, environ []string) error {
	if keep == "" {
		return nil
	}
	if environ == nil {
		environ = os.Environ()
	}
	if found := recordedSecrets(keep, environ); len(found) > 0 {
		var listed []string
		for _, s := range found {
			listed = append(listed, fmt.Sprintf("%s (in %s)", s.Name, strings.Join(s.Functions, ", ")))
		}
		return fmt.Errorf("the kept cases held the value of %s, and %s is meant to be committed: nothing was appended. Run `fuzz` without those variables (`env -u NAME %s fuzz ...`), or change the functions or inputs that return them",
			strings.Join(listed, "; "), core.CasesFile, core.Name)
	}
	path := filepath.Join(moduleDir, core.CasesFile)
	old, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	text := string(old)
	if text != "" && !strings.HasSuffix(text, "\n") {
		text += "\n"
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, []byte(text+keep), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
