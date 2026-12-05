package pack

import (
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
		"linux-x64=ubuntu-22.04 linux-arm64=ubuntu-22.04-arm darwin-arm64=macos-latest darwin-x64=macos-15-intel win32-x64=windows-latest",
		`github:{"contents":"write"}`,
	}
	if strings.Join(strings.Split(got, "\n"), "|") != strings.Join(want, "|") {
		t.Errorf("release.yml:\n%s\nwant\n%s", got, strings.Join(want, "\n"))
	}
	text, err := os.ReadFile(releaseYML)
	if err != nil {
		t.Fatal(err)
	}
	for _, word := range []string{"npm login", "id-token", "cargo", "crates", "erkamyaman", "rust-anything", "GOOS", "GOARCH"} {
		if strings.Contains(string(text), word) {
			t.Errorf("release.yml has %q", word)
		}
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
	{"homebrew", "HOMEBREW_TAP_TOKEN"},
	{"scoop", "SCOOP_BUCKET_TOKEN"},
}

var releaseJobs = []string{"check", "build", "github", "channels", "homebrew", "scoop"}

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
