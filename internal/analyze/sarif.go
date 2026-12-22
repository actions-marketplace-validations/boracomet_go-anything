package analyze

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/risks"
)

// SARIF output of `analyze` (rust-anything's `sarif.rs`): each sampled place of a risk as a note,
// for a code-scanning view. It holds migration advice and places, never source text, a recorded
// value or a path of this machine.

const noSourceFiles = "no source files of a supported language"

type sarifText struct {
	Text string `json:"text"`
}

type sarifRule struct {
	ID                   string         `json:"id"`
	ShortDescription     sarifText      `json:"shortDescription"`
	FullDescription      sarifText      `json:"fullDescription"`
	Help                 sarifText      `json:"help"`
	DefaultConfiguration sarifLevel     `json:"defaultConfiguration"`
	Properties           sarifRuleExtra `json:"properties"`
}

type sarifLevel struct {
	Level string `json:"level"`
}

type sarifRuleExtra struct {
	Tags []string `json:"tags"`
}

type sarifResult struct {
	RuleID    string          `json:"ruleId"`
	RuleIndex int             `json:"ruleIndex"`
	Level     string          `json:"level"`
	Message   sarifText       `json:"message"`
	Locations []sarifLocation `json:"locations"`
}

type sarifLocation struct {
	PhysicalLocation struct {
		ArtifactLocation struct {
			URI string `json:"uri"`
		} `json:"artifactLocation"`
		Region struct {
			StartLine int `json:"startLine"`
		} `json:"region"`
	} `json:"physicalLocation"`
}

type sarifNotification struct {
	Level   string    `json:"level"`
	Message sarifText `json:"message"`
}

type sarifInvocation struct {
	ExecutionSuccessful        bool                `json:"executionSuccessful"`
	ToolExecutionNotifications []sarifNotification `json:"toolExecutionNotifications"`
}

type sarifDriver struct {
	Name           string      `json:"name"`
	Version        string      `json:"version"`
	InformationURI string      `json:"informationUri"`
	Rules          []sarifRule `json:"rules"`
}

type sarifRun struct {
	Tool struct {
		Driver sarifDriver `json:"driver"`
	} `json:"tool"`
	Invocations []sarifInvocation `json:"invocations"`
	Results     []sarifResult     `json:"results"`
}

type sarifLog struct {
	Schema  string     `json:"$schema"`
	Version string     `json:"version"`
	Runs    []sarifRun `json:"runs"`
}

// SARIF renders the report as SARIF 2.1.0, version being this program's. prefix is the analyzed
// folder below its repository (`apps/web/`), as code scanning reads a path from the repository's
// root. warnings go in as notifications: pass each through [SARIFNotification].
func (r *Report) SARIF(version, prefix string, warnings []string) ([]byte, error) {
	present := map[string]risks.Risk{}
	for _, u := range r.Units {
		for _, risk := range u.Risks {
			present[risk.Risk.Name()] = risk.Risk
		}
	}
	ids := make([]string, 0, len(present))
	for id := range present {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	run := sarifRun{Results: []sarifResult{}}
	run.Tool.Driver = sarifDriver{Name: core.Name, Version: version, InformationURI: "https://github.com/boracomet/go-anything", Rules: []sarifRule{}}
	for _, id := range ids {
		guidance := sarifText{present[id].Guidance()}
		run.Tool.Driver.Rules = append(run.Tool.Driver.Rules, sarifRule{
			ID: id, ShortDescription: sarifText{present[id].Title()}, FullDescription: guidance, Help: guidance,
			DefaultConfiguration: sarifLevel{"note"}, Properties: sarifRuleExtra{[]string{"migration"}},
		})
	}
	for _, u := range r.Units {
		for _, risk := range u.Risks {
			run.Results = append(run.Results, sarifResults(u.ID, risk, slices.Index(ids, risk.Risk.Name()), prefix)...)
		}
	}
	notifications := []sarifNotification{}
	for _, w := range warnings {
		notifications = append(notifications, sarifNotification{"warning", sarifText{w}})
	}
	run.Invocations = []sarifInvocation{{ExecutionSuccessful: true, ToolExecutionNotifications: notifications}}

	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(sarifLog{"https://json.schemastore.org/sarif-2.1.0.json", "2.1.0", []sarifRun{run}}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// sarifResults are the sampled places of one risk of a unit.
func sarifResults(unit string, risk RiskReport, rule int, prefix string) []sarifResult {
	type place struct {
		path string
		line int
	}
	var places []place
	for _, s := range risk.Samples {
		if path, line, ok := samplePlace(s); ok {
			places = append(places, place{path, line})
		}
	}
	message := fmt.Sprintf("Migration advisory for unit `%s`: %s (%s risk)", unit, risk.Risk.Title(), risk.Severity)
	if risk.Count > len(places) {
		message += fmt.Sprintf(", %d occurrences with %s", risk.Count, count(len(places), "sampled location"))
	}
	var out []sarifResult
	for _, p := range places {
		at := sarifLocation{}
		at.PhysicalLocation.ArtifactLocation.URI = sarifURI(prefix + p.path)
		at.PhysicalLocation.Region.StartLine = p.line
		out = append(out, sarifResult{risk.Risk.Name(), rule, "note", sarifText{message + "."}, []sarifLocation{at}})
	}
	return out
}

// samplePlace is the file and the line of a `path:line` sample.
func samplePlace(sample string) (path string, line int, ok bool) {
	i := strings.LastIndex(sample, ":")
	if i <= 0 {
		return "", 0, false
	}
	line, err := strconv.Atoi(sample[i+1:])
	return sample[:i], line, err == nil && line > 0
}

// sarifURI is a slashed path as a relative URI reference: every byte but the unreserved ones of
// RFC 3986 and the slashes is escaped.
func sarifURI(path string) string {
	var b strings.Builder
	for i := 0; i < len(path); i++ {
		c := path[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', strings.IndexByte("-._~/", c) >= 0:
			b.WriteByte(c)
		default:
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

// SARIFNotification is a warning of `analyze` without what it says of the repository (a path, a
// value of a package.json): that stays on this machine's terminal.
func SARIFNotification(warning string) string {
	if strings.HasPrefix(warning, noSourceFiles) {
		return noSourceFiles
	}
	return "analyze reported an input warning; see stderr for details"
}

// gitPlace moves git to another repository than the folder's own: a hook sets it, for one.
var gitPlace = []string{"GIT_DIR", "GIT_WORK_TREE", "GIT_COMMON_DIR", "GIT_INDEX_FILE", "GIT_OBJECT_DIRECTORY",
	"GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_NAMESPACE", "GIT_PREFIX"}

// RepositoryPrefix is the analyzed folder below its Git repository (`apps/web/`), "" at its root or
// outside one. warning is set when the repository is there and git could not say.
func RepositoryPrefix(root string) (prefix, warning string) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", ""
	}
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = real
	}
	for dir := abs; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			break
		}
		if dir == filepath.Dir(dir) {
			return "", ""
		}
	}
	cmd := exec.Command("git", "-C", abs, "rev-parse", "--show-prefix")
	cmd.Env = slices.DeleteFunc(os.Environ(), func(kv string) bool {
		name, _, _ := strings.Cut(kv, "=")
		return slices.Contains(gitPlace, name)
	})
	out, err := cmd.Output()
	switch {
	case errors.Is(err, exec.ErrNotFound):
		return "", ""
	case err != nil:
		return "", "could not read the analyzed folder's place in its Git repository (git rev-parse --show-prefix failed); locations are relative to the analyzed folder"
	}
	return strings.TrimRight(string(out), "\r\n"), ""
}
