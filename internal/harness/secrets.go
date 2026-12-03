package harness

import (
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// secretNameParts are the parts of an environment variable's name that say its value is a
// secret (rust-anything's SECRET_NAME_PARTS).
var secretNameParts = []string{"SECRET", "TOKEN", "PASSWORD", "PASSWD", "PASSPHRASE", "CREDENTIAL", "API_KEY", "PRIVATE_KEY"}

// minSecretChars is the shortest value taken for a secret: a shorter one is too likely to be an
// ordinary word to say it was recorded by accident.
const minSecretChars = 8

// lineHolds is whether one line of a recording holds value: in one of its decoded strings or
// keys (a driver may escape `<` as `<`, and the escape differs between languages), or, for
// a line that is not JSON, as written.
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

// Secret is an environment variable with a secret-looking name whose value a recording holds,
// with the functions (or classes) whose cases hold it: "?" for a line that is not a case.
type Secret struct {
	Name      string
	Functions []string
}

// recordedSecrets lists the secret-looking variables of environ (NAME=value) whose value is in
// the recorded cases. Only names come back, never values.
func recordedSecrets(cases string, environ []string) []Secret {
	var found []Secret
	for _, kv := range environ {
		name, value, ok := strings.Cut(kv, "=")
		if !ok || len([]rune(value)) < minSecretChars {
			continue
		}
		upper, secret := strings.ToUpper(name), false
		for _, part := range secretNameParts {
			secret = secret || strings.Contains(upper, part)
		}
		if !secret {
			continue
		}
		var fns []string
		for _, line := range strings.Split(cases, "\n") {
			if strings.TrimSpace(line) == "" || !lineHolds(line, value) {
				continue
			}
			fn := "?"
			if v, err := jsonv.Parse([]byte(line)); err == nil {
				for _, k := range []string{"fn", "class"} {
					if s, ok := v.Get(k); ok && s.Kind() == jsonv.String {
						fn = s.Str()
						break
					}
				}
			}
			known := false
			for _, f := range fns {
				known = known || f == fn
			}
			if !known {
				fns = append(fns, fn)
			}
		}
		if len(fns) > 0 {
			found = append(found, Secret{Name: name, Functions: fns})
		}
	}
	sort.Slice(found, func(i, j int) bool { return found[i].Name < found[j].Name })
	return found
}

// discardRecording takes a recording away: removed, or, when its folder does not let it be
// removed, emptied. It says which.
func discardRecording(path string) (string, error) {
	if err := os.Remove(path); err == nil || errors.Is(err, os.ErrNotExist) {
		return "removed", nil
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		return "", err
	}
	return "emptied", nil
}

// refuseRecordedSecrets fails, before the new recording is written to path, when it holds the
// value of a secret-looking environment variable: cases.jsonl is meant to be committed. The
// recording that is there stays when it holds none; else it is taken away too.
func refuseRecordedSecrets(path, fresh string, environ []string) error {
	found := recordedSecrets(fresh, environ)
	if len(found) == 0 {
		return nil
	}
	done := "not written, and the previous recording was kept"
	if previous, err := os.ReadFile(path); err != nil {
		done = "not written"
	} else if len(recordedSecrets(string(previous), environ)) > 0 {
		how, err := discardRecording(path)
		if err != nil {
			return fmt.Errorf("the recording holds an environment secret and %s could be neither removed nor emptied: delete it by hand", path)
		}
		done = "not written, and the previous recording, which held one too, was " + how
	}
	var listed []string
	for _, s := range found {
		listed = append(listed, fmt.Sprintf("%s (in %s)", s.Name, strings.Join(s.Functions, ", ")))
	}
	return fmt.Errorf("the recording held the value of %s, and %s is meant to be committed: it was %s. Record without those variables (`env -u NAME %s record ...`), or change the functions or inputs that return them",
		strings.Join(listed, "; "), core.CasesFile, done, core.Name)
}
