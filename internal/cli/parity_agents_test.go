package cli

import (
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
	"github.com/boracomet/go-anything/internal/profile"
	"github.com/boracomet/go-anything/internal/shadow"
	"github.com/boracomet/go-anything/internal/spec"
)

// Ports of rust-anything's tests/package.rs, tests/tools.rs, tests/skill.rs and tests/plugin.rs
// that cmd_agents_test.go does not already cover. rust-anything keeps its whole-app guide in
// skills/rust-anything/whole-app.md; go-anything keeps it in SKILL.md ("## A whole app" and
// "### Rules for a whole app"), so the checks of whole-app.md read that part of SKILL.md.

func skillText(t *testing.T) string { return readFile(t, filepath.Join(skillDir(t), "SKILL.md")) }

// oneLine is text with its whitespace runs made single spaces.
func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// package_dry_run_names_what_it_counts (tests/package.rs)
func TestParityPackageDryRunNamesWhatItCounts(t *testing.T) {
	root := pcliProject(t, map[string]string{
		"package.json": `{"name":"add-go","version":"1.0.0"}`,
		"src/add.ts":   "export function add(a: number, b: number): number {\n  return a + b;\n}\n",
	})
	dir := pcliBridge(t, root, "src/add.ts", "add-go")
	out, stderr, err := pcliCLI(t, "package", "--dry-run", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, stderr)
	}
	first, _, _ := strings.Cut(out, "\n")
	rest, ok := strings.CutPrefix(first, "Would write ")
	if !ok {
		t.Fatal(first)
	}
	count, rest, _ := strings.Cut(rest, " ")
	n, err := strconv.Atoi(count)
	if err != nil {
		t.Fatal(first)
	}
	word := "files"
	if n == 1 {
		word = "file"
	}
	if !strings.HasPrefix(rest, word+" for add-go@1.0.0 in ") {
		t.Fatal(first)
	}
}

// replay_timeout_says_its_default_is_the_one_record_saved (tests/tools.rs)
func TestParityReplayTimeoutSaysItsDefaultIsTheOneRecordSaved(t *testing.T) {
	cmd, _, err := NewRoot().Find([]string{"app", "replay"})
	if err != nil {
		t.Fatal(err)
	}
	if usage := cmd.Flags().Lookup("timeout").Usage; !strings.Contains(usage, "saved by app record") {
		t.Errorf("--timeout: %s", usage)
	}
	var tool spec.Tool
	for _, x := range spec.Tools() {
		if x.Name == "app_replay" {
			tool = x
		}
	}
	p, ok := tool.Param("timeout")
	if !ok || !strings.Contains(p.Description, "saved by `app record`") {
		t.Errorf("app_replay timeout: %q", p.Description)
	}
}

// app_record_and_front_door_help_name_servers_and_libraries_like_the_mcp_tools (tests/tools.rs)
func TestParityAppRecordAndFrontDoorHelpNameServersAndLibraries(t *testing.T) {
	help := func(sub string) string {
		cmd, _, err := NewRoot().Find([]string{"app", sub})
		if err != nil {
			t.Fatal(err)
		}
		return oneLine(cmd.Long + " " + cmd.Flags().FlagUsages())
	}
	record, door := help("record"), help("front-door")
	var missing []string
	if !strings.Contains(record, "CLI or server") {
		missing = append(missing, "app record's help does not say it records a CLI or server")
	}
	if !strings.Contains(record, "http/") {
		missing = append(missing, "app record's help does not say where the HTTP cases go (go/app-cases/http/)")
	}
	if !strings.Contains(door, "CLI, server or library") {
		missing = append(missing, "app front-door's help does not say it covers a CLI, server or library")
	}
	if !strings.Contains(door, "library gets a module") {
		missing = append(missing, "app front-door's help does not say a library gets a module")
	}
	var tool spec.Tool
	for _, x := range spec.Tools() {
		if x.Name == "app_front_door" {
			tool = x
		}
	}
	if !strings.Contains(tool.Description, "CLI, server or library") {
		missing = append(missing, "the app_front_door tool does not say it covers a CLI, server or library")
	}
	if _, ok := tool.Param("library"); !ok {
		missing = append(missing, "the app_front_door tool takes no `library`")
	}
	for _, x := range spec.Tools() {
		if x.Name == "app_record" && (!strings.Contains(x.Description, "CLI or server") || !strings.Contains(x.Description, "http/")) {
			missing = append(missing, "the app_record tool does not say it records a CLI or server, HTTP cases in http/")
		}
	}
	if len(missing) > 0 {
		t.Error(strings.Join(missing, "; "))
	}
}

// the_skill_names_the_registry_commands_files_variable_and_tools_of_the_binary (tests/plugin.rs)
func TestParityTheSkillNamesTheRegistryCommandsFilesVariableAndTools(t *testing.T) {
	skill := skillText(t)
	line := oneLine(skill)
	for _, sub := range []string{"waive", "attest", "fallbacks"} {
		if !strings.Contains(line, "obligations "+sub) {
			t.Errorf("the skill does not cite `obligations %s`", sub)
		}
	}
	for _, want := range []string{app.JournalEnv, evidence.BindingsFile, core.GoDir + "/obligations-decisions.toml", core.GoDir + "/obligations-fallbacks.jsonl"} {
		if !strings.Contains(skill, want) {
			t.Errorf("the skill does not cite %s", want)
		}
	}
	for _, tool := range []string{"obligations", "obligations_check", "obligations_fallbacks"} {
		if !strings.Contains(skill, "`"+tool+"`") {
			t.Errorf("SKILL.md omits %s", tool)
		}
	}
	for _, key := range []string{"`obligation`", "`cases`", "`reason`", "[[bind]]"} {
		if !strings.Contains(skill, key) {
			t.Errorf("the skill does not describe %s", key)
		}
	}
}

// each_of_the_four_rules_is_pinned_on_the_sentence_that_forbids (tests/plugin.rs)
func TestParityEachOfTheFourRulesIsPinnedOnTheSentenceThatForbids(t *testing.T) {
	_, rules, ok := strings.Cut(skillText(t), "\n### Rules for a whole app\n")
	if !ok {
		t.Fatal("the skill has no whole-app rules")
	}
	if end := strings.Index(rules, "\n#"); end >= 0 {
		rules = rules[:end]
	}
	items := regexp.MustCompile(`(?m)^\d\. `).Split(rules, -1)[1:]
	if len(items) != 4 {
		t.Fatalf("%d rules: %q", len(items), items)
	}
	pins := [][]string{
		{"Never declare the port finished", "lists a blocker or fails", "the items waived, the families attested and the obligations bound by hand"},
		{"Never run `go-anything obligations waive` or `obligations attest` on your own initiative", "never write a binding on your own either"},
		{"Never delete or hand-edit `go/obligations-decisions.toml`, `go/obligations-fallbacks.jsonl`", "never to a case that fails or does not reach the obligation"},
		{"Never change a recorded case to make a port match"},
	}
	for i, item := range items {
		for _, phrase := range pins[i] {
			if !strings.Contains(oneLine(item), phrase) {
				t.Errorf("rule %d: `%s` is gone", i+1, phrase)
			}
		}
	}
}

// the_skill_description_names_every_language_the_crate_does (tests/plugin.rs): Go has no crate
// description; the languages the binary claims are the ones it can record (a harness driver).
func TestParityTheSkillDescriptionNamesEveryLanguageTheBinaryRecords(t *testing.T) {
	skill := skillText(t)
	description := ""
	for _, l := range strings.Split(skill, "\n") {
		if d, ok := strings.CutPrefix(l, "description: "); ok {
			description = d
			break
		}
	}
	for _, l := range harness.Drivers.Languages() {
		if !strings.Contains(description, l.DisplayName()) {
			t.Errorf("the skill description does not name %s", l.DisplayName())
		}
	}
}

// words are the words of a text without the punctuation around them.
func words(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(text) {
		out[strings.Trim(w, ",.;:()`")] = true
	}
	return out
}

// the_languages_shadow_refuses_are_named_where_the_docs_tell_you_to_run_it (tests/skill.rs): step
// 4 of SKILL.md names every recorded language `shadow` has no module for.
func TestParityTheLanguagesShadowRefusesAreNamedInStepFour(t *testing.T) {
	_, step, ok := strings.Cut(skillText(t), "## 4. Ship it safely")
	if !ok {
		t.Fatal("SKILL.md has no step 4")
	}
	step, _, _ = strings.Cut(step, "\n## ")
	named := words(step)
	for _, l := range harness.Drivers.Languages() {
		if !shadow.Shadowers.Has(l) && !named[l.DisplayName()] {
			t.Errorf("step 4 of SKILL.md does not name %s, which `shadow` refuses", l.DisplayName())
		}
	}
}

// the_skill_names_every_language_profile_refuses (tests/skill.rs)
func TestParityTheSkillNamesEveryLanguageProfileRefuses(t *testing.T) {
	_, paragraph, ok := strings.Cut(skillText(t), "`profile` runs a real workload")
	if !ok {
		t.Fatal("SKILL.md does not say what profile runs")
	}
	paragraph, _, _ = strings.Cut(paragraph, "\n\n")
	named := words(paragraph)
	for _, l := range harness.Drivers.Languages() {
		if profile.Profilers.Has(l) {
			continue
		}
		if !named[l.DisplayName()] {
			t.Errorf("the profile paragraph does not name %s, which `profile` refuses", l.DisplayName())
		}
		_, _, err := pcliCLI(t, "profile", "--lang", string(l), t.TempDir(), "--", "true")
		if err == nil || !strings.Contains(err.Error(), "workloads") {
			t.Errorf("%s: not the language refusal: %v", l.DisplayName(), err)
		}
	}
}

// the_docs_name_every_language_bridge_refuses_batches_for (tests/skill.rs): the batch bullet of
// SKILL.md names C, whose bridge refuses `--batch`.
func TestParityTheSkillNamesTheLanguageBridgeRefusesBatchesFor(t *testing.T) {
	_, bullet, ok := strings.Cut(skillText(t), "- Items and other arguments:")
	if !ok {
		t.Fatal("SKILL.md does not say what a batch takes")
	}
	bullet, _, _ = strings.Cut(bullet, "\n- ")
	if !words(bullet)["C"] || !strings.Contains(bullet, "`--batch` is not available") {
		t.Fatalf("the batch bullet does not name C: %s", bullet)
	}
}
