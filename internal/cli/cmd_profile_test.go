package cli

import (
	"strings"
	"testing"
)

// The Android flags are refused without `--profile android`, and the profile with what does not
// apply to a device, before anything is read or run.
func TestAndroidFlagsNeedTheAndroidProfile(t *testing.T) {
	dir := t.TempDir()
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"build", dir, "--abi", "x86"}, "`--abi`, `--api`, `--ndk` and `--jni-libs` need `--profile android`"},
		{[]string{"build", dir, "--api", "30"}, "`--abi`, `--api`, `--ndk` and `--jni-libs` need `--profile android`"},
		{[]string{"build", dir, "--profile", "ios"}, `invalid --profile "ios": use host or android`},
		{[]string{"record", dir, "--device", "emulator-5554"}, "`--device` needs `--profile android`"},
		{[]string{"record", dir, "--profile", "android", "--sandbox"}, "`--sandbox` runs the original on this machine; it does not apply to `--profile android`"},
		{[]string{"diff", dir, "--jni-libs", "x"}, "`--device` and `--jni-libs` need `--profile android`"},
	} {
		if _, err := runCLI(t, c.args...); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("%v: %v", c.args, err)
		}
	}
}
