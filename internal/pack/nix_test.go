package pack

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

const flakeNix = "../../flake.nix"

// flakeSources are the files flake.nix builds from (its fileset): the vendor hash is over what
// `go mod vendor` writes for exactly these.
var flakeSources = []string{"go.mod", "go.sum", "cmd", "internal", "skills"}

// The vendorHash in flake.nix is the one Nix's buildGoModule computes: the SHA-256 of the NAR of
// the folder `go mod vendor` writes for the flake's sources. When go.mod or go.sum change, this
// test fails and prints the new hash to put in flake.nix. Nix is not needed: the NAR is written
// here. It needs every module in the module cache (it does not download).
// flakeGo is the Go release line the committed vendorHash was computed with.
const flakeGo = "go1.27"

func TestFlakeVendorHash(t *testing.T) {
	need(t, "go")
	text, err := os.ReadFile(flakeNix)
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile(`vendorHash = "(sha256-[A-Za-z0-9+/=]+)";`).FindStringSubmatch(string(text))
	if m == nil {
		t.Fatal("flake.nix has no vendorHash")
	}
	for _, src := range flakeSources {
		if !strings.Contains(string(text), "./"+src+"\n") {
			t.Errorf("flake.nix does not build from ./%s", src)
		}
	}
	// What `go mod vendor` writes depends on the Go release that runs it (CI's Go 1.25 gives
	// another hash than Go 1.27). The committed hash is the one for the Go line nixpkgs builds
	// with; compare only under that release.
	if out, err := exec.Command("go", "env", "GOVERSION").Output(); err != nil || !strings.HasPrefix(strings.TrimSpace(string(out)), flakeGo) {
		t.Skipf("the vendor hash is checked with %s, the Go nixpkgs builds flake.nix with; this is %s", flakeGo, strings.TrimSpace(string(out)))
	}
	repo, _ := filepath.Abs(filepath.Join("..", ".."))
	work := t.TempDir()
	for _, src := range flakeSources {
		if err := os.Symlink(filepath.Join(repo, src), filepath.Join(work, src)); err != nil {
			t.Fatal(err)
		}
	}
	vendor := filepath.Join(t.TempDir(), "vendor")
	cmd := exec.Command("go", "mod", "vendor", "-o", vendor)
	cmd.Dir = work
	cmd.Env = append(os.Environ(), "GOFLAGS=-mod=mod", "GOPROXY=off", "GOWORK=off")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("go mod vendor (offline, from the module cache): %v\n%s", err, out)
	}
	h := sha256.New()
	if err := writeNAR(h, vendor); err != nil {
		t.Fatal(err)
	}
	got := "sha256-" + base64.StdEncoding.EncodeToString(h.Sum(nil))
	if got != m[1] {
		t.Errorf("flake.nix has vendorHash = %q; go.mod or go.sum changed, so it is now:\n\tvendorHash = %q;", m[1], got)
	}
}

func TestNARMatchesNix(t *testing.T) {
	// A NAR of a one-file folder, written by hand from the format nix-store --dump writes.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("hi\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var b strings.Builder
	if err := writeNAR(&b, dir); err != nil {
		t.Fatal(err)
	}
	var want strings.Builder
	for _, s := range []string{"nix-archive-1", "(", "type", "directory", "entry", "(", "name", "a", "node", "(", "type", "regular", "contents", "hi\n", ")", ")", ")"} {
		narString(&want, s)
	}
	if b.String() != want.String() {
		t.Errorf("NAR differs:\n%q\n%q", b.String(), want.String())
	}
}

// writeNAR writes the Nix archive of path: the serialisation Nix hashes for a fixed-output folder.
func writeNAR(w io.Writer, path string) error {
	narString(w, "nix-archive-1")
	return narNode(w, path)
}

func narString(w io.Writer, s string) {
	var n [8]byte
	binary.LittleEndian.PutUint64(n[:], uint64(len(s)))
	w.Write(n[:])
	io.WriteString(w, s)
	if pad := (8 - len(s)%8) % 8; pad > 0 {
		w.Write(make([]byte, pad))
	}
}

func narNode(w io.Writer, path string) error {
	info, err := os.Lstat(path)
	if err != nil {
		return err
	}
	narString(w, "(")
	narString(w, "type")
	switch {
	case info.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(path)
		if err != nil {
			return err
		}
		narString(w, "symlink")
		narString(w, "target")
		narString(w, target)
	case info.IsDir():
		narString(w, "directory")
		entries, err := os.ReadDir(path)
		if err != nil {
			return err
		}
		var names []string
		for _, e := range entries {
			names = append(names, e.Name())
		}
		sort.Strings(names) // byte order, as Nix sorts
		for _, name := range names {
			narString(w, "entry")
			narString(w, "(")
			narString(w, "name")
			narString(w, name)
			narString(w, "node")
			if err := narNode(w, filepath.Join(path, name)); err != nil {
				return err
			}
			narString(w, ")")
		}
	default:
		narString(w, "regular")
		if info.Mode()&0o111 != 0 {
			narString(w, "executable")
			narString(w, "")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		narString(w, "contents")
		narString(w, string(data))
	}
	narString(w, ")")
	return nil
}
