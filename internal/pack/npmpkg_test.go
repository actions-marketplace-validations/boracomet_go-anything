package pack

import (
	"archive/tar"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const npmDir = "../../npm/go-anything"

func TestNPMPackageFiles(t *testing.T) {
	need(t, "npm")
	out := run(t, npmDir, nil, "npm", "pack", "--dry-run", "--json", "--ignore-scripts")
	var packs []struct {
		Name  string `json:"name"`
		Files []struct {
			Path string `json:"path"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(out), &packs); err != nil || len(packs) != 1 {
		t.Fatalf("npm pack --dry-run: %v\n%s", err, out)
	}
	var got []string
	for _, f := range packs[0].Files {
		got = append(got, f.Path)
	}
	want := "LICENSE-APACHE LICENSE-MIT NOTICE README.md bin/go-anything.js lib/install.js lib/platform.js lib/postinstall.js package.json"
	if strings.Join(got, " ") != want {
		t.Errorf("the tarball holds\n%s\nwant\n%s", strings.Join(got, " "), want)
	}

	var pkg struct {
		Name    string
		Version string
		Private bool
		Bin     map[string]string
		Scripts map[string]string
	}
	data, err := os.ReadFile(filepath.Join(npmDir, "package.json"))
	if err != nil || json.Unmarshal(data, &pkg) != nil {
		t.Fatal(err)
	}
	if !pkg.Private || pkg.Name != "go-anything" || pkg.Version != "0.0.0-dev" || pkg.Bin["go-anything"] != "bin/go-anything.js" {
		t.Errorf("package.json: %+v", pkg)
	}
	// What the package carries names the owner's repository and nothing of the reference's.
	for _, rel := range append(got, ".gitignore") {
		text, err := os.ReadFile(filepath.Join(npmDir, rel))
		if err != nil {
			continue
		}
		if strings.HasSuffix(rel, "NOTICE") || strings.HasPrefix(rel, "LICENSE") {
			continue
		}
		for _, word := range []string{"rustanything", "erkamyaman", "Erkam", "hello@", "discord", "rust-anything", "sponsor"} {
			if strings.Contains(strings.ToLower(string(text)), strings.ToLower(word)) {
				t.Errorf("%s names %q", rel, word)
			}
		}
	}
	for _, name := range []string{"LICENSE-MIT", "LICENSE-APACHE", "NOTICE"} {
		a, _ := os.ReadFile(filepath.Join(npmDir, name))
		b, _ := os.ReadFile(filepath.Join("..", "..", name))
		if len(a) == 0 || string(a) != string(b) {
			t.Errorf("%s differs from the repository's", name)
		}
	}
}

// release makes what release.yml uploads for this platform from a binary built here: the archive
// and SHA256SUMS, in a folder a server can serve.
func release(t *testing.T, version string) (folder string, key string) {
	t.Helper()
	host, ok := Host()
	if !ok {
		t.Skip("this machine is not a platform of the release matrix")
	}
	key = strings.Replace(host.Key, "-gnu", "", 1)
	bin := filepath.Join(t.TempDir(), "go-anything")
	run(t, "", nil, "go", "build", "-trimpath", "-ldflags", "-X github.com/boracomet/go-anything/internal/cli.Version="+version,
		"-o", bin, filepath.Join("..", "..", "cmd", "go-anything"))
	data, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	name := "go-anything-v" + version + "-" + key
	folder = t.TempDir()
	file, err := os.Create(filepath.Join(folder, name+".tar.gz"))
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name + "/go-anything", Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	archive, _ := os.ReadFile(file.Name())
	sum := sha256.Sum256(archive)
	if err := os.WriteFile(filepath.Join(folder, "SHA256SUMS"), []byte(fmt.Sprintf("%s  %s.tar.gz\n", hex.EncodeToString(sum[:]), name)), 0o644); err != nil {
		t.Fatal(err)
	}
	return folder, key
}

// installed is a copy of the npm package with the version of a release that exists on a local
// server; the copy has no binary yet.
func installed(t *testing.T, version string) string {
	t.Helper()
	dir := t.TempDir()
	if err := copyTree(npmDir, dir); err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(filepath.Join(dir, "package.json"))
	data = []byte(strings.Replace(string(data), `"0.0.0-dev"`, `"`+version+`"`, 1))
	if err := os.WriteFile(filepath.Join(dir, "package.json"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func launch(dir string, env []string, stdin string, args ...string) (string, error) {
	cmd := exec.Command("node", append([]string{filepath.Join(dir, "bin", "go-anything.js")}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

func TestNPMLauncherInstallsFromARelease(t *testing.T) {
	need(t, "node", "tar")
	const version = "9.9.9-rehearsal.1"
	folder, key := release(t, version)
	server := httptest.NewServer(http.FileServer(http.Dir(folder)))
	defer server.Close()
	env := []string{"GO_ANYTHING_DOWNLOAD_BASE=" + server.URL}

	// Run for the first time: the binary of this version is downloaded, checked and run.
	dir := installed(t, version)
	out, err := launch(dir, env, "", "--version")
	if err != nil || !strings.HasSuffix(out, "go-anything version "+version) || !strings.Contains(out, "downloading go-anything-v"+version+"-"+key) {
		t.Fatalf("first run: %v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join(dir, "binaries", key, "go-anything")); err != nil {
		t.Errorf("the binary was not kept: %v", err)
	}
	// The second run uses it and downloads nothing: the server is gone.
	server.Close()
	if out, err := launch(dir, env, "", "--version"); err != nil || out != "go-anything version "+version {
		t.Errorf("second run: %v\n%s", err, out)
	}
	// The MCP server through the launcher: standard input and output reach the binary.
	init := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}` + "\n"
	if out, err := launch(dir, nil, init, "mcp"); err != nil || !strings.Contains(out, `"serverInfo"`) || !strings.Contains(out, version) {
		t.Errorf("mcp: %v\n%s", err, out)
	}
	// The exit status of the binary is the command's.
	if _, err := launch(dir, nil, "", "no-such-command"); err == nil {
		t.Error("a command the binary refuses exited 0")
	}
}

func TestNPMPostinstall(t *testing.T) {
	need(t, "node", "tar")
	const version = "9.9.9-rehearsal.2"
	folder, key := release(t, version)
	server := httptest.NewServer(http.FileServer(http.Dir(folder)))
	defer server.Close()
	post := func(dir string, env ...string) (string, error) {
		cmd := exec.Command("node", filepath.Join(dir, "lib", "postinstall.js"))
		cmd.Env = append(os.Environ(), append([]string{"GO_ANYTHING_DOWNLOAD_BASE=" + server.URL}, env...)...)
		out, err := cmd.CombinedOutput()
		return string(out), err
	}
	binary := func(dir string) string { return filepath.Join(dir, "binaries", key, "go-anything") }

	dir := installed(t, version)
	if out, err := post(dir, "GO_ANYTHING_SKIP_DOWNLOAD=1"); err != nil || strings.Contains(out, "downloading") {
		t.Errorf("GO_ANYTHING_SKIP_DOWNLOAD=1: %v\n%s", err, out)
	}
	if _, err := os.Stat(binary(dir)); err == nil {
		t.Error("the install script downloaded with GO_ANYTHING_SKIP_DOWNLOAD=1")
	}
	if out, err := post(dir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(binary(dir)); err != nil {
		t.Errorf("the install script left no binary: %v", err)
	}
	// GO_ANYTHING_BINARY runs another binary, with nothing downloaded.
	bare := installed(t, version)
	if out, err := launch(bare, []string{"GO_ANYTHING_BINARY=" + binary(dir), "GO_ANYTHING_DOWNLOAD_BASE=http://127.0.0.1:1"}, "", "--version"); err != nil || out != "go-anything version "+version {
		t.Errorf("GO_ANYTHING_BINARY: %v\n%s", err, out)
	}
}

func TestNPMInstallRefusesWhatNothingVouchesFor(t *testing.T) {
	need(t, "node", "tar")
	const version = "9.9.9-rehearsal.3"
	folder, key := release(t, version)
	archive := filepath.Join(folder, "go-anything-v"+version+"-"+key+".tar.gz")
	sums, _ := os.ReadFile(filepath.Join(folder, "SHA256SUMS"))
	server := httptest.NewServer(http.FileServer(http.Dir(folder)))
	defer server.Close()
	env := []string{"GO_ANYTHING_DOWNLOAD_BASE=" + server.URL}
	refused := func(what, want string) {
		t.Helper()
		dir := installed(t, version)
		out, err := launch(dir, env, "", "--version")
		if err == nil || !strings.Contains(out, want) {
			t.Errorf("%s: %v\n%s", what, err, out)
		}
		if _, err := os.Stat(filepath.Join(dir, "binaries")); err == nil {
			t.Errorf("%s: something was installed", what)
		}
	}

	if err := os.WriteFile(filepath.Join(folder, "SHA256SUMS"), []byte(strings.Repeat("0", 64)+"  go-anything-v"+version+"-"+key+".tar.gz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	refused("a wrong checksum", "does not match SHA256SUMS")
	if err := os.WriteFile(filepath.Join(folder, "SHA256SUMS"), []byte(strings.Repeat("0", 64)+"  something-else.tar.gz\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	refused("no checksum for the archive", "does not list")
	if err := os.Remove(filepath.Join(folder, "SHA256SUMS")); err != nil {
		t.Fatal(err)
	}
	refused("no SHA256SUMS", "HTTP 404")
	if err := os.WriteFile(filepath.Join(folder, "SHA256SUMS"), sums, 0o644); err != nil {
		t.Fatal(err)
	}
	// A truncated archive no longer matches.
	data, _ := os.ReadFile(archive)
	if err := os.WriteFile(archive, data[:len(data)/2], 0o644); err != nil {
		t.Fatal(err)
	}
	refused("a cut-short download", "does not match SHA256SUMS")

	// The package of this repository is a development version: nothing to download for it.
	out, err := launch(npmDir, env, "", "--version")
	if err == nil || !strings.Contains(out, "development checkout") {
		t.Errorf("the development version: %v\n%s", err, out)
	}
}
