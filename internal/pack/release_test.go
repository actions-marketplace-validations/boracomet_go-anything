package pack

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"
)

const releaseYML = "../../.github/workflows/release.yml"

func rubyYAML(t *testing.T, script string, args ...string) string {
	t.Helper()
	need(t, "ruby")
	return run(t, "", nil, "ruby", append([]string{"-ryaml", "-rjson", "-e", script}, args...)...)
}

// The release workflow runs on tags only and builds each platform on a runner of its own. Only the
// jobs of the package channels use a secret, each its own, and each is skipped when the `channels`
// job says the secret is not set.
func TestReleaseWorkflowShape(t *testing.T) {
	got := rubyYAML(t, `doc = YAML.safe_load(File.read(ARGV[0]), aliases: false)
on = doc['on'] || doc[true]
puts on.keys.to_json, on['push'].keys.to_json, on['push']['tags'].to_json
puts doc['permissions'].to_json
puts doc['jobs'].keys.to_json
puts doc['jobs']['build']['strategy']['matrix']['include'].map { |m| m['key'] + '=' + m['os'] }.join(' ')
puts doc['jobs'].select { |_, j| j['permissions'] }.map { |k, j| k + ':' + j['permissions'].to_json }.join(' ')`, releaseYML)
	want := []string{
		// JSON, not Ruby's inspect, which writes a hash differently from one Ruby version to the next.
		`["push"]`, `["tags"]`, `["v*"]`, `{"contents":"read"}`, `[` + strings.Join(quoted(releaseJobs), ",") + `]`,
		"linux-x64=ubuntu-22.04 linux-arm64=ubuntu-22.04-arm darwin-arm64=macos-15-intel darwin-x64=macos-15-intel win32-x64=windows-latest",
		`github:{"contents":"write"}`,
	}
	if strings.Join(strings.Split(got, "\n"), "|") != strings.Join(want, "|") {
		t.Errorf("release.yml:\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
	text, err := os.ReadFile(releaseYML)
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"npm login", "id-token", "cargo", "crates", "erkamyaman", "rust-anything", "GOOS"} {
		if strings.Contains(string(text), word) {
			t.Errorf("release.yml has %q", word)
		}
	}
	// darwin-arm64 is the one cross-build (macOS arm64 runners are often out of capacity): it is
	// built on the Intel runner with GOARCH=arm64, and no other entry sets goarch.
	if n := strings.Count(string(text), "goarch:"); n != 1 || !strings.Contains(string(text), "key: darwin-arm64, goarch: arm64 }") {
		t.Errorf("release.yml sets goarch %d times; want it once, on darwin-arm64", n)
	}
	if !strings.Contains(string(text), "internal/cli.Version=") {
		t.Error("the version is not set with -ldflags -X")
	}

	// job=secret for every secret a job reads, and the condition of each job.
	got = rubyYAML(t, `doc = YAML.safe_load(File.read(ARGV[0]), aliases: false)
doc['jobs'].each do |name, job|
  job.to_json.scan(/secrets\.([A-Z_]+)/).flatten.uniq.sort.each { |s| puts "#{name}=#{s}" }
end
doc['jobs'].each { |name, job| puts "#{name} if #{job['if']}" if job['if'] }`, releaseYML)
	var uses, conds []string
	for _, line := range strings.Split(got, "\n") {
		if strings.Contains(line, " if ") {
			conds = append(conds, line)
		} else if line != "" {
			uses = append(uses, line)
		}
	}
	var wantUses, wantConds []string
	for _, ch := range releaseChannels {
		wantUses = append(wantUses, "channels="+ch.secret)
	}
	for _, ch := range releaseChannels {
		wantUses = append(wantUses, ch.job+"="+ch.secret)
		wantConds = append(wantConds, ch.job+" if needs.channels.outputs."+ch.job+" == 'true' && !contains(github.ref_name, '-')")
	}
	sortStrings(wantUses)
	sortStrings(uses)
	if strings.Join(uses, " ") != strings.Join(wantUses, " ") {
		t.Errorf("secrets used:\n%s\nwant\n%s", strings.Join(uses, "\n"), strings.Join(wantUses, "\n"))
	}
	if strings.Join(conds, "\n") != strings.Join(wantConds, "\n") {
		t.Errorf("job conditions:\n%s\nwant\n%s", strings.Join(conds, "\n"), strings.Join(wantConds, "\n"))
	}
}

// The channel jobs of release.yml, in order, and the secret each needs.
var releaseChannels = []struct{ job, secret string }{
	{"npm", "NPM_TOKEN"},
}

var releaseJobs = []string{"check", "build", "github", "channels", "npm"}

func quoted(words []string) []string {
	var out []string
	for _, w := range words {
		out = append(out, `"`+w+`"`)
	}
	return out
}

func sortStrings(s []string) { sort.Strings(s) }

// The channels job writes true for a secret that is set and false for one that is not, and the
// line it writes is the one the channel's job reads.
func TestReleaseChannelsSkipWithoutSecrets(t *testing.T) {
	step := rubyYAML(t, `doc = YAML.safe_load(File.read(ARGV[0]), aliases: false)
puts doc['jobs']['channels']['steps'][0]['run']`, releaseYML)
	outputs := rubyYAML(t, `doc = YAML.safe_load(File.read(ARGV[0]), aliases: false)
doc['jobs']['channels']['outputs'].each { |k, v| puts "#{k}=#{v}" }`, releaseYML)
	for _, ch := range releaseChannels {
		if !strings.Contains(outputs, ch.job+"=${{ steps.check.outputs."+ch.job+" }}") {
			t.Errorf("channels does not output %s:\n%s", ch.job, outputs)
		}
	}
	for _, set := range []bool{false, true} {
		out := filepath.Join(t.TempDir(), "out")
		cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", step)
		cmd.Env = append(os.Environ(), "GITHUB_OUTPUT="+out)
		for _, ch := range releaseChannels {
			value := ""
			if set {
				value = "x"
			}
			cmd.Env = append(cmd.Env, ch.secret+"="+value)
		}
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("%v\n%s", err, b)
		}
		data, _ := os.ReadFile(out)
		for _, ch := range releaseChannels {
			want := fmt.Sprintf("%s=%v\n", ch.job, set)
			if !strings.Contains(string(data), want) {
				t.Errorf("secrets set=%v: %q lacks %q", set, data, want)
			}
		}
	}
}

// The build, check and archive steps run here, as the runner of this platform runs them, on a tag
// that is not released: the binary says the tag's version, and the archive holds what the npm
// package expects.
func TestReleaseBuildStepsRunHere(t *testing.T) {
	host, ok := Host()
	if !ok || runtime.GOOS == "windows" {
		t.Skip("the Windows archive step needs 7z; this machine is not a platform of the matrix")
	}
	key := strings.Replace(strings.Replace(host.Key, "-gnu", "", 1), "linux-x64", "linux-x64", 1)
	work := t.TempDir()
	repo, _ := filepath.Abs(filepath.Join("..", ".."))
	for _, name := range []string{"go.mod", "go.sum", "cmd", "internal", "skills", "LICENSE-MIT", "NOTICE", "README.md"} {
		if err := os.Symlink(filepath.Join(repo, name), filepath.Join(work, name)); err != nil {
			t.Fatal(err)
		}
	}
	steps := map[string]string{}
	for _, name := range []string{"Build", "Check the binary", "Archive"} {
		steps[name] = rubyYAML(t, `doc = YAML.safe_load(File.read(ARGV[0]), aliases: false)
puts doc['jobs']['build']['steps'].find { |s| s['name'] == ARGV[1] }['run']`, releaseYML, name)
	}
	osName := map[string]string{"linux": "Linux", "darwin": "macOS"}[runtime.GOOS]
	env := []string{"GITHUB_REF_NAME=v9.9.9-rehearsal.1", "RUNNER_OS=" + osName, "KEY=" + key, "CGO_ENABLED=1"}
	for _, name := range []string{"Build", "Check the binary", "Archive"} {
		// GitHub runs `shell: bash` as bash --noprofile --norc -eo pipefail.
		run(t, work, env, "bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", steps[name])
	}
	archive := filepath.Join(work, "dist", "go-anything-v9.9.9-rehearsal.1-"+key+".tar.gz")
	listing := run(t, work, nil, "tar", "tzf", archive)
	for _, want := range []string{"/go-anything", "/LICENSE-MIT", "/NOTICE", "/README.md"} {
		if !strings.Contains(listing, want+"\n") && !strings.HasSuffix(listing, want) {
			t.Errorf("the archive lacks %s:\n%s", want, listing)
		}
	}
	extracted := t.TempDir()
	run(t, "", nil, "tar", "xzf", archive, "-C", extracted)
	if got := run(t, "", nil, filepath.Join(extracted, "go-anything-v9.9.9-rehearsal.1-"+key, "go-anything"), "--version"); got != "go-anything 9.9.9-rehearsal.1" {
		t.Errorf("the archived binary says %q", got)
	}
}

func TestReleaseRefusesATagThatIsNotAVersion(t *testing.T) {
	step := rubyYAML(t, `doc = YAML.safe_load(File.read(ARGV[0]), aliases: false)
puts doc['jobs']['check']['steps'].find { |s| s['name'] == 'The tag is a version' }['run']`, releaseYML)
	for tag, ok := range map[string]bool{"v1.2.3": true, "v0.1.0-rc.1": true, "v10.20.30": true, "v1.2": false, "v1.2.3.4": false, "vnext": false, "1.2.3": false, "v1.2.3-": false} {
		cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", step)
		cmd.Env = append(os.Environ(), "GITHUB_REF_NAME="+tag)
		out, err := cmd.CombinedOutput()
		if (err == nil) != ok {
			t.Errorf("tag %s: accepted=%v, want %v\n%s", tag, err == nil, ok, out)
		}
	}
}

// The Linux packages step runs here as a Linux runner runs it, on a binary that is a stand-in: it
// writes one .deb and one .rpm per architecture into dist/, which the github job uploads and
// lists in SHA256SUMS. It installs the pinned nfpm, so it needs the network the first time.
func TestReleaseLinuxPackagesStep(t *testing.T) {
	if testing.Short() {
		t.Skip("installs nfpm")
	}
	need(t, "bash", "go")
	step := rubyYAML(t, `doc = YAML.safe_load(File.read(ARGV[0]), aliases: false)
s = doc['jobs']['build']['steps'].find { |s| s['name'] == 'Linux packages' }
puts s['if'], s['env'].to_json
puts s['run']`, releaseYML)
	lines := strings.SplitN(step, "\n", 3)
	if lines[0] != "runner.os == 'Linux'" || !strings.Contains(lines[1], `"NFPM_VERSION":"v2.`) {
		t.Fatalf("the step:\n%s", step)
	}
	var env struct{ NFPM_VERSION, GOTOOLCHAIN string }
	if err := json.Unmarshal([]byte(lines[1]), &env); err != nil {
		t.Fatal(err)
	}
	repo, _ := filepath.Abs(filepath.Join("..", ".."))
	temp := t.TempDir()
	for _, key := range []string{"linux-x64", "linux-arm64"} {
		work := t.TempDir()
		for _, name := range []string{"nfpm.yaml", "LICENSE-MIT", "NOTICE"} {
			if err := os.Symlink(filepath.Join(repo, name), filepath.Join(work, name)); err != nil {
				t.Fatal(err)
			}
		}
		dir := filepath.Join(work, "dist", "go-anything-v9.9.9-"+key)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "go-anything"), []byte("#!/bin/sh\necho stand-in\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		run(t, work, []string{"GITHUB_REF_NAME=v9.9.9", "KEY=" + key, "RUNNER_TEMP=" + temp, "NFPM_VERSION=" + env.NFPM_VERSION, "GOTOOLCHAIN=" + env.GOTOOLCHAIN},
			"bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", lines[2])
		entries, _ := os.ReadDir(filepath.Join(work, "dist"))
		var got []string
		for _, e := range entries {
			if !e.IsDir() {
				got = append(got, e.Name())
			}
		}
		want := map[string]string{
			"linux-x64":   "go-anything-9.9.9-1.x86_64.rpm go-anything_9.9.9-1_amd64.deb",
			"linux-arm64": "go-anything-9.9.9-1.aarch64.rpm go-anything_9.9.9-1_arm64.deb",
		}[key]
		if strings.Join(got, " ") != want {
			t.Errorf("%s: dist holds %v, want %s", key, got, want)
		}
		if _, err := os.Stat(filepath.Join(work, "nfpm")); err == nil {
			t.Errorf("%s: the step left nfpm/ behind", key)
		}
	}
}

// The npm job publishes folders. npm reads a bare a/b as the GitHub repository a/b, so each folder
// has to start with "./" (v0.4.1 published nothing because it did not). node and npm are stand-ins.
func TestReleaseNpmPublishesFolders(t *testing.T) {
	step := rubyYAML(t, `doc = YAML.safe_load(File.read(ARGV[0]), aliases: false)
puts doc['jobs']['npm']['steps'].find { |s| s['name'] == 'Publish to npm' }['run']`, releaseYML)
	if _, err := exec.LookPath("jq"); err != nil {
		t.Skip("jq is not installed")
	}
	dir := t.TempDir()
	write := func(name, text string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	write("bin/node", "#!/bin/sh\necho npm-out/there\necho npm-out/new\n")
	write("bin/npm", "#!/bin/sh\nif [ \"$1\" = view ]; then [ \"$2\" = there@1.2.3 ]; exit; fi\necho \"$*\" >> npm.log\n")
	write("npm-out/there/package.json", `{"name":"there"}`)
	write("npm-out/new/package.json", `{"name":"new"}`)
	cmd := exec.Command("bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", step)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GITHUB_REF_NAME=v1.2.3", "PATH="+filepath.Join(dir, "bin")+":"+os.Getenv("PATH"))
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, b)
	}
	log, _ := os.ReadFile(filepath.Join(dir, "npm.log"))
	if want := "publish ./npm-out/new --access public\n"; string(log) != want {
		t.Errorf("npm was called with %q, want %q", log, want)
	}
}
