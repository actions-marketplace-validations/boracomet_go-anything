package doctor

import (
	"fmt"
	"strings"

	"github.com/boracomet/go-anything/internal/android"
)

// The Android rows (rust-anything's `android_ndk`, `android_adb` and `android_build_tools`),
// none of them required: Android is a profile of Java and Kotlin units, not a language. The
// reference's fourth row, the Rust Android targets, has no counterpart: Go cross-compiles for
// GOOS=android with its own toolchain.
func androidChecks(r Runner) []Check {
	return []Check{androidNDK(), androidADB(r), buildToolsCheck(findSDKTools())}
}

// findNDK and findSDKTools look on this machine; tests stand in for them.
var (
	findNDK      = func() (string, error) { return android.NDKRoot("") }
	findSDKTools = android.SDKTools
)

// androidNDK is the NDK `build --profile android` links with.
func androidNDK() Check {
	c := Check{Name: "Android NDK", Status: OK}
	ndk, err := findNDK()
	if err != nil {
		c.Status, c.Detail = Missing, err.Error()
		c.Fix = `sdkmanager "ndk;28.0.13004108"  (or set ANDROID_NDK_HOME to an installed NDK)`
		return c
	}
	c.Detail = ndk
	return c
}

// androidADB is adb, which `record`/`diff --profile android` reach a device with.
func androidADB(r Runner) Check {
	c := Check{Name: "Android adb", Status: OK}
	banner := ""
	adb, err := r.LookPath("adb")
	if err != nil {
		// Not on PATH: the SDK's own platform-tools, where record and diff find it too.
		if p, sdkErr := android.ADBPath(); sdkErr == nil {
			adb, err = p, nil
		}
	}
	if err == nil {
		banner, err = r.Run("", nil, adb, "version")
	}
	if err != nil {
		c.Status, c.Detail = Missing, "`adb` not found or did not run; recording and diffing on a device needs it"
		c.Fix = `sdkmanager "platform-tools"  (or install Android Studio's SDK tools), then put its platform-tools folder on PATH`
		return c
	}
	c.Detail, _, _ = strings.Cut(banner, "\n")
	return c
}

// buildToolsCheck is the SDK's d8 and android.jar, which on-device `record` and `diff` dex the
// driver with.
func buildToolsCheck(d8, jar string, err error) Check {
	c := Check{Name: "Android build-tools", Status: OK}
	if err != nil {
		c.Status, c.Detail = Missing, fmt.Sprintf("%v; `record --profile android` on a device needs them", err)
		c.Fix = `sdkmanager "build-tools;35.0.0" "platforms;android-35"`
		return c
	}
	c.Detail = d8 + " and " + jar
	return c
}
