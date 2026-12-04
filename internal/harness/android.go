package harness

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/android"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

// The Android profile of record and diff (rust-anything's `record_android` and `diff_android`):
// the same runs as on this machine, with each driver started on a connected device through adb
// instead (android.Device.DriverCommand). The driver's results come back on the descriptor a
// local driver writes them to, so the time limits, restarts and comparisons are the host's.

type deviceKey struct{}

// OnDevice is ctx with every driver of record and diff run on the device d (`--profile android`).
func OnDevice(ctx context.Context, d *android.Device) context.Context {
	return context.WithValue(ctx, deviceKey{}, d)
}

func deviceOf(ctx context.Context) *android.Device {
	d, _ := ctx.Value(deviceKey{}).(*android.Device)
	return d
}

// androidDriver is a Driver that runs on an Android device: the program and the arguments that
// run r there, the environment env set on the device.
type androidDriver interface {
	AndroidCommand(r Run, d *android.Device, env []string) (string, []string, error)
}

// CheckAndroid refuses `--profile android` for a unit that does not run on ART.
func CheckAndroid(m *core.Manifest) error {
	if _, ok := mustDriver(m).(androidDriver); !ok {
		return fmt.Errorf("--profile android needs a JVM unit (Java or Kotlin), not %s", m.Language.DisplayName())
	}
	return nil
}

func mustDriver(m *core.Manifest) Driver {
	d, err := Drivers.For(m.Language, m, "")
	if err != nil {
		return nil
	}
	return d
}

// checkDeviceLibrary is checkBuilt and checkFresh on a device: the library built for its ABI.
func checkDeviceLibrary(d *android.Device, moduleDir string, m *core.Manifest) error {
	_, err := d.Library(moduleDir, m, SourcesNewerThan)
	return err
}

// expandClasspath is the class path entries with a `dir/*` entry as the jars of dir.
func expandClasspath(entries []string) []string {
	var out []string
	for _, e := range entries {
		if !strings.HasSuffix(e, "*") {
			out = append(out, e)
			continue
		}
		jars, _ := filepath.Glob(filepath.Join(strings.TrimSuffix(e, "*"), "*.jar"))
		out = append(out, jars...)
	}
	return out
}

// AndroidCommand: the driver, the codec and the original's classes (record) or the wrapper's
// before them (diff) compiled for Java 22 (d8 reads no newer class files), dexed into one jar,
// and run by app_process with the classes on its own class path.
func (javaDriver) AndroidCommand(r Run, d *android.Device, env []string) (string, []string, error) {
	if r.Mode == "bench" {
		return "", nil, fmt.Errorf("bench runs on this machine; it has no --profile android")
	}
	m := r.Manifest
	port := r.Mode == "port"
	support, original, ported, err := javaClasses(r.ModuleDir, m, r.Script, port, "22")
	if err != nil {
		return "", nil, err
	}
	classes := original
	if port {
		classes = ported
	}
	inputs := append(expandClasspath(classes), support)
	work := filepath.Join(r.ModuleDir, WorkDir, "android-device", "java-"+r.Mode)
	jar, err := android.Dex(work, inputs)
	if err != nil {
		return "", nil, err
	}
	root, err := m.OriginalRoot(r.ModuleDir)
	if err != nil {
		return "", nil, err
	}
	targets, err := javaTargetsFile(r.ModuleDir, m, root)
	if err != nil {
		return "", nil, err
	}
	push := [][2]string{{jar, "driver.jar"}, {r.Inputs, "inputs.json"}, {targets, "targets.json"}}
	props, err := deviceLibrary(r, d, &push)
	if err != nil {
		return "", nil, err
	}
	return d.DriverCommand(push, env, props, "goanything.GoAnythingDriver",
		[]string{r.Mode, d.Remote("inputs.json"), d.Remote("targets.json"), "@self", "@self"})
}

// AndroidCommand: the driver jar kotlinc compiled with its runtime, dexed, run by app_process.
func (kotlinDriver) AndroidCommand(r Run, d *android.Device, env []string) (string, []string, error) {
	if r.Mode == "bench" {
		return "", nil, fmt.Errorf("bench runs on this machine; it has no --profile android")
	}
	jar, err := kotlinCompile(r, r.Mode == "port")
	if err != nil {
		return "", nil, err
	}
	work := filepath.Join(r.ModuleDir, WorkDir, "android-device", "kotlin-"+r.Mode)
	dexed, err := android.Dex(work, []string{jar})
	if err != nil {
		return "", nil, err
	}
	push := [][2]string{{dexed, "driver.jar"}, {r.Inputs, "inputs.json"}}
	props, err := deviceLibrary(r, d, &push)
	if err != nil {
		return "", nil, err
	}
	return d.DriverCommand(push, env, props, "GoAnythingDriver", []string{d.Remote("inputs.json"), r.Mode})
}

// deviceLibrary adds the port's library for the device's ABI to what a port run pushes, and
// returns the property that names it to the wrapper.
func deviceLibrary(r Run, d *android.Device, push *[][2]string) ([]string, error) {
	if r.Mode != "port" {
		return nil, nil
	}
	lib, err := d.Library(r.ModuleDir, r.Manifest, SourcesNewerThan)
	if err != nil {
		return nil, err
	}
	name := filepath.Base(lib)
	*push = append(*push, [2]string{lib, name})
	return []string{"go-anything.lib." + codegen.LibName(r.Manifest) + "=" + d.Remote(name)}, nil
}

// deviceEnv is what a driver on the device runs with: the variables the run adds to this
// machine's environment (the unit's switch, the pinned clock), not this machine's own.
func deviceEnv(added []string) []string {
	var out []string
	for _, kv := range added {
		if k, _, ok := strings.Cut(kv, "="); ok && k != "" && !strings.ContainsAny(k, " '\"") {
			out = append(out, kv)
		}
	}
	return out
}
