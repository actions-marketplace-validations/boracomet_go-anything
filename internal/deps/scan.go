package deps

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"

	"github.com/pelletier/go-toml/v2"
)

// RepoDep is a direct dependency declared by a repository manifest that matched the catalog.
type RepoDep struct {
	Declared  string    `json:"declared"`
	Ecosystem Ecosystem `json:"ecosystem"`
	Dev       bool      `json:"dev"`
	Source    string    `json:"source"`
	Entry     Entry     `json:"entry"`
}

// UnknownDep is a direct dependency declared by a repository manifest with no catalog entry.
type UnknownDep struct {
	Name      string    `json:"name"`
	Ecosystem Ecosystem `json:"ecosystem"`
	Dev       bool      `json:"dev"`
	Source    string    `json:"source"`
}

type declaredDep struct {
	name      string
	ecosystem Ecosystem
	dev       bool
	source    string
}

// IsDirTarget decides whether a CLI/MCP target refers to a repository folder rather than a package name.
func IsDirTarget(target string) bool {
	if target == "." || target == ".." {
		return true
	}
	if strings.HasPrefix(target, "./") || strings.HasPrefix(target, "../") || filepath.IsAbs(target) {
		return true
	}
	info, err := os.Stat(target)
	if err != nil || !info.IsDir() {
		return false
	}
	// If a folder contains a supported manifest, treat it as a repository target.
	for _, name := range []string{"package.json", "requirements.txt", "pyproject.toml"} {
		if st, err := os.Stat(filepath.Join(target, name)); err == nil && !st.IsDir() {
			return true
		}
	}
	// Scoped npm names (@scope/pkg) or names present in the catalog prefer lookup if no manifest exists.
	if strings.HasPrefix(target, "@") {
		return false
	}
	if cat, err := Default(); err == nil {
		if matches, err := cat.Lookup(target, ""); err == nil && len(matches) > 0 {
			return false
		}
	}
	return true
}

// ScanReport reads direct dependencies from package.json, requirements.txt, and pyproject.toml
// in root and matches each against the embedded catalog.
func ScanReport(root, ecosystem string) (*Report, error) {
	cat, err := Default()
	if err != nil {
		return nil, err
	}
	var filterEco Ecosystem
	if ecosystem != "" {
		filterEco, err = ParseEcosystem(ecosystem)
		if err != nil {
			return nil, err
		}
	}
	st, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", root, err)
	}
	if !st.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", root)
	}

	var (
		manifests []string
		rawDeps   []declaredDep
	)

	if filterEco == "" || filterEco == EcosystemNPM {
		pkgPath := filepath.Join(root, "package.json")
		if isRegularFile(pkgPath) {
			deps, err := readPackageJSON(pkgPath)
			if err != nil {
				return nil, err
			}
			manifests = append(manifests, "package.json")
			rawDeps = append(rawDeps, deps...)
		}
	}

	if filterEco == "" || filterEco == EcosystemPyPI {
		reqPath := filepath.Join(root, "requirements.txt")
		if isRegularFile(reqPath) {
			deps, err := readRequirementsTxt(root, reqPath)
			if err != nil {
				return nil, err
			}
			manifests = append(manifests, "requirements.txt")
			rawDeps = append(rawDeps, deps...)
		}
		pyprojPath := filepath.Join(root, "pyproject.toml")
		if isRegularFile(pyprojPath) {
			deps, err := readPyprojectTOML(pyprojPath)
			if err != nil {
				return nil, err
			}
			manifests = append(manifests, "pyproject.toml")
			rawDeps = append(rawDeps, deps...)
		}
	}

	if len(manifests) == 0 {
		if filterEco != "" {
			return nil, fmt.Errorf("no %s manifest found in %s", filterEco, root)
		}
		return nil, fmt.Errorf("no package.json, requirements.txt, or pyproject.toml found in %s", root)
	}

	// Deduplicate by (ecosystem, normalized name); non-dev takes precedence over dev.
	type depKey struct {
		eco  Ecosystem
		norm string
	}
	merged := map[depKey]declaredDep{}
	for _, d := range rawDeps {
		k := depKey{eco: d.ecosystem, norm: NormalizeName(d.ecosystem, d.name)}
		prev, ok := merged[k]
		if !ok {
			merged[k] = d
			continue
		}
		if prev.dev && !d.dev {
			merged[k] = d
		}
	}

	ordered := make([]declaredDep, 0, len(merged))
	for _, d := range merged {
		ordered = append(ordered, d)
	}
	sort.Slice(ordered, func(i, j int) bool {
		if ordered[i].ecosystem != ordered[j].ecosystem {
			return ordered[i].ecosystem < ordered[j].ecosystem
		}
		if ordered[i].dev != ordered[j].dev {
			return !ordered[i].dev
		}
		return ordered[i].name < ordered[j].name
	})

	var (
		known   []RepoDep
		unknown []UnknownDep
		devCnt  int
	)
	for _, d := range ordered {
		if d.dev {
			devCnt++
		}
		matches, _ := cat.Lookup(d.name, string(d.ecosystem))
		if len(matches) > 0 {
			known = append(known, RepoDep{
				Declared:  d.name,
				Ecosystem: d.ecosystem,
				Dev:       d.dev,
				Source:    d.source,
				Entry:     matches[0],
			})
		} else {
			unknown = append(unknown, UnknownDep{
				Name:      d.name,
				Ecosystem: d.ecosystem,
				Dev:       d.dev,
				Source:    d.source,
			})
		}
	}

	return &Report{
		Schema:    Schema,
		Mode:      "scan",
		Root:      root,
		Ecosystem: string(filterEco),
		Manifests: manifests,
		Packages:  known,
		Unknown:   unknown,
		Counts: &Counts{
			Total:   len(ordered),
			Known:   len(known),
			Unknown: len(unknown),
			Dev:     devCnt,
		},
	}, nil
}

func isRegularFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && !st.IsDir()
}

func readPackageJSON(path string) ([]declaredDep, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	var doc struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}
	var out []declaredDep
	for name := range doc.Dependencies {
		out = append(out, declaredDep{
			name:      name,
			ecosystem: EcosystemNPM,
			dev:       false,
			source:    "package.json",
		})
	}
	for name := range doc.DevDependencies {
		out = append(out, declaredDep{
			name:      name,
			ecosystem: EcosystemNPM,
			dev:       true,
			source:    "package.json",
		})
	}
	return out, nil
}

func readRequirementsTxt(root, path string) ([]declaredDep, error) {
	rootCanon := canonPath(root)
	var names []string
	var err error
	names, err = readReqFile(rootCanon, path, names, map[string]bool{})
	if err != nil {
		return nil, err
	}
	out := make([]declaredDep, 0, len(names))
	for _, n := range names {
		out = append(out, declaredDep{
			name:      n,
			ecosystem: EcosystemPyPI,
			dev:       false,
			source:    "requirements.txt",
		})
	}
	return out, nil
}

func canonPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	return p
}

// readReqFile follows `-r` / `--requirement` includes within the repository root without cycling.
func readReqFile(rootCanon, file string, out []string, seen map[string]bool) ([]string, error) {
	key := canonPath(file)
	if !(key == rootCanon || strings.HasPrefix(key, rootCanon+string(filepath.Separator))) || seen[key] {
		return out, nil
	}
	seen[key] = true
	data, err := os.ReadFile(key)
	if err != nil {
		return out, fmt.Errorf("reading %s: %w", file, err)
	}
	dir := filepath.Dir(key)
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		rest, ok := strings.CutPrefix(line, "--requirement")
		if !ok {
			rest, ok = strings.CutPrefix(line, "-r")
		}
		if ok {
			included := strings.TrimLeft(rest, "= \t")
			if i := strings.Index(included, "#"); i >= 0 {
				included = included[:i]
			}
			included = strings.TrimSpace(included)
			if included != "" && !filepath.IsAbs(included) {
				target := filepath.Join(dir, included)
				if isRegularFile(target) {
					out, err = readReqFile(rootCanon, target, out, seen)
					if err != nil {
						return out, err
					}
				}
			}
			continue
		}
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, "-") {
			continue
		}
		if n, ok := requirementName(line); ok {
			out = append(out, n)
		}
	}
	return out, nil
}

// requirementName parses the PEP 508 distribution name from a requirement line, rejecting VCS URLs and local paths.
func requirementName(spec string) (string, bool) {
	spec = strings.TrimSpace(spec)
	end := 0
	for i, c := range spec {
		if !(unicode.IsLetter(c) || unicode.IsDigit(c) || strings.ContainsRune("-_.", c)) {
			break
		}
		end = i + len(string(c))
	}
	name := spec[:end]
	if name == "" || !isASCIIAlnum(name[0]) {
		return "", false
	}
	rest := strings.TrimLeft(spec[end:], " \t\r\n")
	if rest == "" || strings.ContainsRune("[(=<>!~;,@#", rune(rest[0])) {
		return NormalizeName(EcosystemPyPI, name), true
	}
	return "", false
}

func isASCIIAlnum(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
}

func readPyprojectTOML(path string) ([]declaredDep, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	var doc struct {
		Project struct {
			Dependencies         []string            `toml:"dependencies"`
			OptionalDependencies map[string][]string `toml:"optional-dependencies"`
		} `toml:"project"`
		DependencyGroups map[string][]any `toml:"dependency-groups"`
		Tool             struct {
			Poetry struct {
				Dependencies    map[string]any `toml:"dependencies"`
				DevDependencies map[string]any `toml:"dev-dependencies"`
				Group           map[string]struct {
					Dependencies map[string]any `toml:"dependencies"`
				} `toml:"group"`
			} `toml:"poetry"`
		} `toml:"tool"`
	}
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("parsing %s: %w", path, err)
	}

	var out []declaredDep
	addReq := func(spec string, dev bool) {
		if n, ok := requirementName(spec); ok {
			out = append(out, declaredDep{
				name:      n,
				ecosystem: EcosystemPyPI,
				dev:       dev,
				source:    "pyproject.toml",
			})
		}
	}

	for _, req := range doc.Project.Dependencies {
		addReq(req, false)
	}
	for group, reqs := range doc.Project.OptionalDependencies {
		dev := isDevGroup(group)
		for _, req := range reqs {
			addReq(req, dev)
		}
	}
	// PEP 735 [dependency-groups] are development/tooling groups by definition.
	for _, items := range doc.DependencyGroups {
		for _, item := range items {
			if s, ok := item.(string); ok {
				addReq(s, true)
			}
		}
	}
	for name := range doc.Tool.Poetry.Dependencies {
		if NormalizeName(EcosystemPyPI, name) == "python" {
			continue
		}
		out = append(out, declaredDep{
			name:      NormalizeName(EcosystemPyPI, name),
			ecosystem: EcosystemPyPI,
			dev:       false,
			source:    "pyproject.toml",
		})
	}
	for name := range doc.Tool.Poetry.DevDependencies {
		if NormalizeName(EcosystemPyPI, name) == "python" {
			continue
		}
		out = append(out, declaredDep{
			name:      NormalizeName(EcosystemPyPI, name),
			ecosystem: EcosystemPyPI,
			dev:       true,
			source:    "pyproject.toml",
		})
	}
	for group, g := range doc.Tool.Poetry.Group {
		dev := isDevGroup(group)
		for name := range g.Dependencies {
			if NormalizeName(EcosystemPyPI, name) == "python" {
				continue
			}
			out = append(out, declaredDep{
				name:      NormalizeName(EcosystemPyPI, name),
				ecosystem: EcosystemPyPI,
				dev:       dev,
				source:    "pyproject.toml",
			})
		}
	}
	return out, nil
}

func isDevGroup(group string) bool {
	switch strings.ToLower(strings.TrimSpace(group)) {
	case "dev", "devel", "development", "test", "tests", "testing", "lint", "linting", "docs", "doc", "typing", "typecheck", "ci", "check":
		return true
	default:
		return false
	}
}
