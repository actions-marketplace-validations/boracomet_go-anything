package harness

import (
	_ "embed"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/lang/php"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func init() { Drivers.Register(core.LangPHP, phpDriver{}) }

//go:embed driver.php
var driverPHP string

// phpDriver runs driver.php with `php`, requiring the original's files, or the port's wrapper
// (php/<name>.php, which loads the library with ext-ffi).
type phpDriver struct{}

func (phpDriver) Script() (string, []byte) {
	return "driver.php", []byte("<?php\n\n" + codegen.PHPCodec() + "\n" + driverPHP)
}

func (phpDriver) Command(r Run) (string, []string) {
	work := filepath.Dir(r.Script)
	root, _ := r.Manifest.OriginalRoot(r.ModuleDir)
	targets := filepath.Join(work, "targets.json")
	if t, err := codegen.PHPTargets(r.Manifest, root); err == nil {
		if data, err := json.Marshal(t); err == nil {
			_ = writeAtomic(targets, data)
		}
	}
	classes, wrapper := "-", "-"
	args := []string{"-d", "memory_limit=-1", "-d", "display_errors=stderr"}
	if r.Mode == "port" || r.Mode == "bench" {
		// The wrapper loads the library with FFI, which the CLI allows by default and a php.ini
		// may turn off: the run turns it on, the system's php.ini stays as it is.
		args = append(args, "-d", "ffi.enable=1")
		wrapper = filepath.Join(r.ModuleDir, codegen.PHPWrapperPath(r.Manifest))
		classes = filepath.Join(work, "php-classes.json")
		if types, err := phpProjectTypes(root, r.Manifest); err == nil {
			if data, err := json.Marshal(types); err == nil {
				_ = writeAtomic(classes, data)
			}
		}
	}
	args = append(args, r.Script, r.Inputs, r.Mode, targets, classes, wrapper)
	if r.Mode == "bench" {
		args = append(args, r.MinMs)
	}
	return "php", args
}

func (phpDriver) Env() []string { return nil }

// ErrorsAgree: the same class, and with --messages the same text. The wrapper throws a Go panic
// as `\Error('Go panic: ...')`, which never agrees with an error of the original.
func (phpDriver) ErrorsAgree(expected, actual jsonv.Value, o mismatch.Options) bool {
	eText, _ := expected.Get("error")
	aText, _ := actual.Get("error")
	if strings.HasPrefix(aText.Str(), "Go panic:") {
		return false
	}
	eClass := strings.TrimPrefix(mismatch.ErrorClass(expected), "\\")
	aClass := strings.TrimPrefix(mismatch.ErrorClass(actual), "\\")
	if eClass != aClass {
		return false
	}
	return !o.Messages || eText.Str() == aText.Str()
}

// phpProjectTypes maps every type (lower case, as PHP compares class names) the project's other
// files declare to its file: the wrapper replaces the unit's files only, and an exception class
// the original throws lives elsewhere. The first file wins when two declare one name.
func phpProjectTypes(root string, m *core.Manifest) (map[string]string, error) {
	ported := map[string]bool{}
	for _, e := range m.Exports {
		ported[e.File] = true
	}
	for _, k := range m.Kept {
		ported[k.File] = true
	}
	ws, err := (php.Plugin{}).Discover(root)
	if err != nil {
		return nil, err
	}
	files := make([]string, 0, len(ws.Files))
	for _, f := range ws.Files {
		if f.Kind == lang.Source {
			files = append(files, f.Path)
		}
	}
	sort.Strings(files)
	types := map[string]string{}
	for _, f := range files {
		if ported[f] {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f)))
		if err != nil {
			return nil, err
		}
		for _, name := range php.DeclaredTypes(data) {
			if _, taken := types[strings.ToLower(name)]; !taken {
				types[strings.ToLower(name)] = filepath.Join(root, filepath.FromSlash(f))
			}
		}
	}
	return types, nil
}
