package pack

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"encoding/json"
	"io"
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
	want := "LICENSE-MIT NOTICE README.md bin/go-anything.js lib/platform.js package.json"
	if strings.Join(got, " ") != want {
		t.Errorf("the tarball holds\n%s\nwant\n%s", strings.Join(got, " "), want)
	}

	var pkg struct {
		Name                 string
		Version              string
		Private              bool
		Bin                  map[string]string
		Scripts              map[string]string
		OptionalDependencies map[string]string
	}
	data, err := os.ReadFile(filepath.Join(npmDir, "package.json"))
	if err != nil || json.Unmarshal(data, &pkg) != nil {
		t.Fatal(err)
	}
	if !pkg.Private || pkg.Name != "go-anything" || pkg.Version != "0.0.0-dev" || pkg.Bin["go-anything"] != "bin/go-anything.js" || len(pkg.Scripts) != 0 {
		t.Errorf("package.json: %+v", pkg)
	}
	// One optional package per platform of the release, and no install script.
	if len(pkg.OptionalDependencies) != len(npmKeys) {
		t.Errorf("optionalDependencies: %v", pkg.OptionalDependencies)
	}
	for _, key := range npmKeys {
		if pkg.OptionalDependencies["go-anything-"+key] != "0.0.0-dev" {
			t.Errorf("optionalDependencies lacks go-anything-%s: %v", key, pkg.OptionalDependencies)
		}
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
	for _, name := range []string{"LICENSE-MIT", "NOTICE"} {
		a, _ := os.ReadFile(filepath.Join(npmDir, name))
		b, _ := os.ReadFile(filepath.Join("..", "..", name))
		if len(a) == 0 || string(a) != string(b) {
			t.Errorf("%s differs from the repository's", name)
		}
	}
}

// The platform keys of the release, the same in release.yml, lib/platform.js and the script.
var npmKeys = []string{"darwin-arm64", "darwin-x64", "linux-arm64", "linux-x64", "win32-x64"}

// fakeRelease makes the five archives release.yml uploads: the one of this machine holds a binary
// built here, the others a stand-in. It returns the folder and this machine's key.
func fakeRelease(t *testing.T, version string) (folder, key string) {
	t.Helper()
	host, ok := Host()
	if !ok {
		t.Skip("this machine is not a platform of the release matrix")
	}
	key = strings.Replace(host.Key, "-gnu", "", 1)
	bin := filepath.Join(t.TempDir(), "go-anything")
	run(t, "", nil, "go", "build", "-trimpath", "-ldflags", "-X github.com/boracomet/go-anything/internal/cli.Version="+version,
		"-o", bin, filepath.Join("..", "..", "cmd", "go-anything"))
	real, err := os.ReadFile(bin)
	if err != nil {
		t.Fatal(err)
	}
	folder = t.TempDir()
	for _, k := range npmKeys {
		data := []byte("stand-in for " + k)
		if k == key {
			data = real
		}
		name := "go-anything-v" + version + "-" + k
		if strings.HasPrefix(k, "win32") {
			writeZip(t, filepath.Join(folder, name+".zip"), name+"/go-anything.exe", data)
		} else {
			writeTarGz(t, filepath.Join(folder, name+".tar.gz"), name+"/go-anything", data)
		}
	}
	return folder, key
}

func writeTarGz(t *testing.T, path, name string, data []byte) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(file)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(data)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(data); err != nil {
		t.Fatal(err)
	}
	for _, c := range []io.Closer{tw, gz, file} {
		if err := c.Close(); err != nil {
			t.Fatal(err)
		}
	}
}

func writeZip(t *testing.T, path, name string, data []byte) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(file)
	w, err := zw.Create(name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

// npmPackages runs scripts/npm-packages.mjs on a release folder and returns the folders it
// printed, by package name.
func npmPackages(t *testing.T, version, folder string) (map[string]string, []string) {
	t.Helper()
	out := filepath.Join(t.TempDir(), "npm-out")
	printed := run(t, "", nil, "node", "../../scripts/npm-packages.mjs", version, folder, out)
	dirs := map[string]string{}
	var order []string
	for _, dir := range strings.Split(printed, "\n") {
		order = append(order, filepath.Base(dir))
		dirs[filepath.Base(dir)] = dir
	}
	return dirs, order
}

type npmPkg struct {
	Name                 string
	Version              string
	Private              bool
	OS, CPU, Libc, Files []string
	OptionalDependencies map[string]string
}

func readPkg(t *testing.T, dir string) npmPkg {
	t.Helper()
	var p npmPkg
	data, err := os.ReadFile(filepath.Join(dir, "package.json"))
	if err != nil || json.Unmarshal(data, &p) != nil {
		t.Fatalf("%s/package.json: %v", dir, err)
	}
	return p
}

func TestNPMPackagesFromARelease(t *testing.T) {
	need(t, "node", "tar")
	const version = "9.9.9-rehearsal.1"
	folder, _ := fakeRelease(t, version)
	if _, err := lookPath("unzip"); err != nil {
		if _, err := lookPath("bsdtar"); err != nil {
			t.Skip("neither unzip nor bsdtar to read the Windows zip")
		}
	}
	dirs, order := npmPackages(t, version, folder)
	want := []string{}
	for _, k := range npmKeys {
		want = append(want, "go-anything-"+k)
	}
	want = append(want, "go-anything")
	if strings.Join(order, " ") != strings.Join(want, " ") {
		t.Fatalf("the script printed %v, want %v (platform packages first)", order, want)
	}
	main := readPkg(t, dirs["go-anything"])
	if main.Private || main.Version != version || len(main.OptionalDependencies) != len(npmKeys) {
		t.Errorf("go-anything: %+v", main)
	}
	for _, k := range npmKeys {
		name := "go-anything-" + k
		if main.OptionalDependencies[name] != version {
			t.Errorf("go-anything does not depend on %s@%s: %v", name, version, main.OptionalDependencies)
		}
		p := readPkg(t, dirs[name])
		osName, cpu, _ := strings.Cut(k, "-")
		exe := "go-anything"
		if osName == "win32" {
			exe += ".exe"
		}
		libc := ""
		if osName == "linux" {
			libc = "glibc"
		}
		if p.Name != name || p.Version != version || strings.Join(p.OS, ",") != osName || strings.Join(p.CPU, ",") != cpu ||
			strings.Join(p.Libc, ",") != libc || strings.Join(p.Files, " ") != exe+" LICENSE-MIT NOTICE" {
			t.Errorf("%s: %+v", name, p)
		}
		info, err := os.Stat(filepath.Join(dirs[name], exe))
		if err != nil || info.Mode()&0o111 == 0 {
			t.Errorf("%s: %s is missing or not executable: %v", name, exe, err)
		}
	}

	// A missing archive gives no packages.
	if err := os.Remove(filepath.Join(folder, "go-anything-v"+version+"-win32-x64.zip")); err != nil {
		t.Fatal(err)
	}
	if out, err := runErr("", "node", "../../scripts/npm-packages.mjs", version, folder, t.TempDir()); err == nil || !strings.Contains(out, "missing archive for win32-x64") {
		t.Errorf("a missing archive: %v\n%s", err, out)
	}
}

// installedNPM lays out node_modules as npm installs the packages on this machine: go-anything
// and the platform package of this machine beside it.
func installedNPM(t *testing.T, version string) (main, platformPkg string) {
	t.Helper()
	folder, key := fakeRelease(t, version)
	dirs, _ := npmPackages(t, version, folder)
	modules := filepath.Join(t.TempDir(), "node_modules")
	main = filepath.Join(modules, "go-anything")
	platformPkg = filepath.Join(modules, "go-anything-"+key)
	if err := copyTree(dirs["go-anything"], main); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(dirs["go-anything-"+key], platformPkg); err != nil {
		t.Fatal(err)
	}
	return main, platformPkg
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

func TestNPMLauncherRunsThePlatformPackage(t *testing.T) {
	need(t, "node", "tar")
	const version = "9.9.9-rehearsal.2"
	main, platformPkg := installedNPM(t, version)
	if out, err := launch(main, nil, "", "--version"); err != nil || out != "go-anything "+version {
		t.Fatalf("--version: %v\n%s", err, out)
	}
	// The MCP server through the launcher: standard input and output reach the binary.
	init := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18","capabilities":{},"clientInfo":{"name":"t","version":"1"}}}` + "\n"
	if out, err := launch(main, nil, init, "mcp"); err != nil || !strings.Contains(out, `"serverInfo"`) || !strings.Contains(out, version) {
		t.Errorf("mcp: %v\n%s", err, out)
	}
	// The exit status of the binary is the command's.
	if _, err := launch(main, nil, "", "no-such-command"); err == nil {
		t.Error("a command the binary refuses exited 0")
	}
	// GO_ANYTHING_BINARY runs another binary.
	bin := filepath.Join(platformPkg, "go-anything")
	moved := filepath.Join(t.TempDir(), "go-anything")
	if err := os.Rename(bin, moved); err != nil {
		t.Fatal(err)
	}
	if out, err := launch(main, nil, "", "--version"); err == nil || !strings.Contains(out, "holds no go-anything") {
		t.Errorf("an empty platform package: %v\n%s", err, out)
	}
	if out, err := launch(main, []string{"GO_ANYTHING_BINARY=" + moved}, "", "--version"); err != nil || out != "go-anything "+version {
		t.Errorf("GO_ANYTHING_BINARY: %v\n%s", err, out)
	}
	// Without the platform package (--omit=optional) the command says what to do.
	if err := os.RemoveAll(platformPkg); err != nil {
		t.Fatal(err)
	}
	if out, err := launch(main, nil, "", "--version"); err == nil || !strings.Contains(out, "is not installed") || !strings.Contains(out, "--omit=optional") {
		t.Errorf("no platform package: %v\n%s", err, out)
	}
	// The package of this repository has no platform package beside it either.
	if out, err := launch(npmDir, nil, "", "--version"); err == nil || !strings.Contains(out, "is not installed") {
		t.Errorf("the repository's package: %v\n%s", err, out)
	}
}
