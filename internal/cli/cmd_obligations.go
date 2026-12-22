package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
	"github.com/boracomet/go-anything/internal/obligations/standing"
	"github.com/boracomet/go-anything/internal/walk"

	// The detectors of the registry: each registers itself from init.
	_ "github.com/boracomet/go-anything/internal/obligations/java"
	_ "github.com/boracomet/go-anything/internal/obligations/php"
	_ "github.com/boracomet/go-anything/internal/obligations/python"
	_ "github.com/boracomet/go-anything/internal/obligations/ts"
)

func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newObligationsCmd()) })
}

func newObligationsCmd() *cobra.Command {
	var (
		language string
		write    bool
		asJSON   bool
		check    bool
		withEvid bool
		detail   string
		scope    analyze.Scope
	)
	cmd := &cobra.Command{
		Use:   "obligations [repo]",
		Short: "List what the original offers: exports, commands, flags, routes, environment variables, error paths",
		Long: `Lists what the original offers, read from its source: exports, commands, flags, routes,
environment variables and the places where it fails on purpose. A family that could not be
listed in full says so, and only exports are ever called complete: commands, flags, routes and
environment variables list what the detectors recognise, for a person to attest; a family no
detector reads is unknown, never none-found. Inventory only: the exit status is 0, except with
--check.

--evidence links each obligation to the recorded cases that exercise it and lists the ones with no
case, each with a candidate input (--json: schema ` + evidence.EvidenceSchema + `; --write also writes
` + evidence.EvidenceFile + `). Only recorded files are read and nothing runs.

--check says what blocks ` + "`app lift`" + ` and how to unblock it, and exits 1 when anything does: an
obligation no recorded case exercises that nobody waived, a family that is not complete and that
nobody attested (or whose attestation no longer matches the ledger), an expected output file with a
` + "`...`" + ` line that matches any number of lines or that cannot be opened, and an entry of
` + standing.FallbacksFile + ` that no recorded case, no registry entry and no waiver covers. It is an
error when ` + evidence.BindingsFile + ` or ` + standing.DecisionsFile + ` is invalid. With --json it prints the
standing (schema ` + standing.StandingSchema + `).

` + "`obligations waive`" + ` and ` + "`obligations attest`" + ` record the decisions that --check asks for; they are a
person's to make.`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repo := "."
			if len(args) == 1 {
				repo = args[0]
			}
			if err := checkDetail(detail, asJSON); err != nil {
				return err
			}
			if check && (write || withEvid) {
				return fmt.Errorf("--check cannot be used with --write or --evidence")
			}
			if check && language != "" {
				// `--check` and `app lift` read the language from the source file: `--lang` is
				// accepted when it says the same.
				if !validLang(language) {
					return fmt.Errorf("invalid value %q for '--lang <LANG>' (possible values: %s)", language, langNames())
				}
				root, err := walk.ResolveRoot(repo)
				if err != nil {
					return err
				}
				declared, err := obligations.ReadSource(root)
				if err != nil {
					return err
				}
				if declared.Lang != core.Lang(language) {
					return fmt.Errorf("`--check` reads the language from %s, as `app lift` does: write `lang = %q` there "+
						"(and `entry = [\"path/to/script\"]` for an executable that is ignored or has no extension), "+
						"then run `go-anything obligations --check` again", obligations.SourceFile, language)
				}
			}
			if check && scope.Active() {
				if err := sameScopeAsSource(repo, scope); err != nil {
					return err
				}
			}
			if asJSON && write {
				return fmt.Errorf("--json and --write cannot be used together")
			}
			if check {
				found, err := standing.Check(repo)
				if err != nil {
					return err
				}
				out := cmd.OutOrStdout()
				if asJSON {
					if err := printJSONDelivered(out, "obligations_check", found, detail); err != nil {
						return err
					}
				} else if _, err := fmt.Fprint(out, standing.Text(found)); err != nil {
					return err
				}
				if found.Blocks() {
					return Verdict("%d item(s) block `app lift`: see above", found.BlockingCount())
				}
				return nil
			}
			if language != "" && !validLang(language) {
				return fmt.Errorf("invalid value %q for '--lang <LANG>' (possible values: %s)", language, langNames())
			}
			if _, err := os.Stat(repo); err != nil {
				if os.IsNotExist(err) {
					return fmt.Errorf("no folder %s", repo)
				}
				return fmt.Errorf("reading %s: %w", repo, err)
			}
			ledger, err := obligations.Build(repo, obligations.Options{Lang: core.Lang(language), Scope: scope})
			if err != nil {
				return fmt.Errorf("listing the obligations of %s: %w", repo, err)
			}
			if write && len(ledger.Obligations) == 0 && len(ledger.Unresolved) == 0 && language == "" {
				// A docs folder or a mistyped path would get an empty ledger (upstream #1740).
				if err := standing.NoSource(repo); err != nil {
					kept := "nothing was written"
					if root, rerr := walk.ResolveRoot(repo); rerr == nil {
						if _, serr := os.Stat(filepath.Join(root, filepath.FromSlash(obligations.LedgerFile))); serr == nil {
							kept = "the ledger written before was left as it was"
						}
					}
					return fmt.Errorf("%w; %s", err, kept)
				}
			}
			out := cmd.OutOrStdout()
			if withEvid {
				found, err := evidence.Compute(repo, ledger)
				if err != nil {
					return err
				}
				switch {
				case write:
					target, err := obligations.Write(repo, ledger)
					if err != nil {
						return err
					}
					fmt.Fprintf(out, "Wrote %s\n", target)
					target, err = evidence.WriteEvidence(repo, found)
					if err != nil {
						return err
					}
					fmt.Fprintf(out, "Wrote %s\n", target)
				case asJSON:
					data, err := found.JSON()
					if err != nil {
						return err
					}
					if data, err = deliverJSON("obligations", data, detail); err != nil {
						return err
					}
					_, err = out.Write(data)
					return err
				default:
					_, err = fmt.Fprint(out, evidence.Text(found))
					return err
				}
				return nil
			}
			switch {
			case asJSON:
				data, err := ledger.JSON()
				if err != nil {
					return err
				}
				if data, err = deliverJSON("obligations", data, detail); err != nil {
					return err
				}
				_, err = out.Write(data)
				return err
			case write:
				target, err := obligations.Write(repo, ledger)
				if err != nil {
					return err
				}
				fmt.Fprintf(out, "Wrote %s\n", target)
				return nil
			}
			_, err = fmt.Fprint(out, obligations.Text(ledger))
			return err
		},
	}
	f := cmd.Flags()
	f.StringVar(&language, "lang", "", "Source language (python, ts, php, ...); "+obligations.SourceFile+" gives it when omitted, or it is detected from the repository. With --check it must match that file")
	f.BoolVar(&write, "write", false, "Write the ledger to "+obligations.LedgerFile+" in the repository instead of printing it")
	f.BoolVar(&asJSON, "json", false, "Print the machine-readable ledger (schema `"+obligations.Schema+"`)")
	f.BoolVar(&withEvid, "evidence", false, "Link each obligation to the recorded cases that exercise it, and list the ones with no case")
	f.StringArrayVar(&scope.Packages, "package", nil, "List only this package (its name or folder), as analyze --package plans it; repeat for more. "+obligations.SourceFile+" gives the scope when omitted, and everything is listed without either. With --check it must match that file")
	f.StringArrayVar(&scope.Include, "include", nil, "List only files matching this gitignore-style pattern; repeat for more")
	f.StringArrayVar(&scope.Exclude, "exclude", nil, "Leave out files matching this gitignore-style pattern; repeat for more")
	f.StringVar(&detail, "detail", "", detailUsage)
	f.BoolVar(&check, "check", false, "Say what blocks `app lift` and how to unblock it; exit 1 when anything does")
	cmd.AddCommand(newWaiveCmd(), newAttestCmd(), newFallbacksCmd())
	return cmd
}

// sameScopeAsSource refuses a `--check` scope that the source file does not hold: `app lift` reads
// the file, so a check of another scope would say nothing about the lift.
func sameScopeAsSource(repo string, scope analyze.Scope) error {
	root, err := walk.ResolveRoot(repo)
	if err != nil {
		return err
	}
	declared, err := obligations.ReadSource(root)
	if err != nil {
		return err
	}
	same := true
	var lines []string
	for _, limit := range []struct {
		key         string
		given, held []string
	}{
		{"package", scope.Packages, declared.Scope.Packages},
		{"include", scope.Include, declared.Scope.Include},
		{"exclude", scope.Exclude, declared.Scope.Exclude},
	} {
		given := map[string]bool{}
		quoted := make([]string, len(limit.given))
		for i, v := range limit.given {
			given[strings.TrimSpace(v)] = true
			quoted[i] = strconv.Quote(v)
		}
		same = same && len(given) == len(limit.held)
		for _, v := range limit.held {
			same = same && given[v]
		}
		if len(quoted) > 0 {
			lines = append(lines, fmt.Sprintf("`%s = [%s]`", limit.key, strings.Join(quoted, ", ")))
		}
	}
	if same {
		return nil
	}
	return fmt.Errorf("`--check` reads the scope from %s, as `app lift` does: write %s there, with no other "+
		"`package`, `include` or `exclude`, then run `go-anything obligations --check` again", obligations.SourceFile, strings.Join(lines, " and "))
}

func newWaiveCmd() *cobra.Command {
	var reason, repo string
	cmd := &cobra.Command{
		Use:   "waive <id>... --reason <why>",
		Short: "Waive obligations no recorded case exercises, with the reason (a person's decision)",
		Long: `Waives obligations no recorded case exercises, with the reason: it writes an ADR in ` + standing.ADRFile + `
and an entry in ` + standing.DecisionsFile + `. An item is an exact id or a pattern with *, expanded now
into the ids that block today. It refuses (and writes nothing) an item that is not blocking, that is
already waived, or that names a file that could not be opened, and a reason that is empty or on
several lines.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			done, err := standing.Waive(repo, args, reason)
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			fmt.Fprintf(out, "Waived %d under %s, written in %s and %s:\n", len(done.Items), done.ADR, standing.ADRFile, standing.DecisionsFile)
			for _, id := range done.Items {
				fmt.Fprintf(out, "  %s\n", id)
			}
			return nil
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "Why these obligations need no recorded case; it goes in the ADR")
	cmd.Flags().StringVar(&repo, "repo", ".", "Repository root")
	_ = cmd.MarkFlagRequired("reason")
	return cmd
}

func newAttestCmd() *cobra.Command {
	var reason, repo string
	cmd := &cobra.Command{
		Use:   "attest <family>... --reason <why>",
		Short: "Attest families the ledger cannot prove complete, with the reason (a person's decision)",
		Long: `Attests families the ledger cannot prove complete, with the reason: it writes an ADR and an entry
that holds the state and a fingerprint of the family, so it stops holding when the ledger of that
family changes. It refuses a family that is complete, one already attested with the current ledger,
and an empty reason. Families: export, command, flag, route, env or error-path.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			families := make([]obligations.Family, len(args))
			for i, a := range args {
				f, err := obligations.ParseFamily(a)
				if err != nil {
					return err
				}
				families[i] = f
			}
			done, err := standing.Attest(repo, families, reason)
			if err != nil {
				return err
			}
			names := make([]string, len(done.Families))
			for i, f := range done.Families {
				names[i] = f.Label()
			}
			fmt.Fprintf(cmd.OutOrStdout(), "Attested %s under %s, written in %s and %s.\n", strings.Join(names, ", "), done.ADR, standing.ADRFile, standing.DecisionsFile)
			return nil
		},
	}
	cmd.Flags().StringVar(&reason, "reason", "", "Why a person vouches for the listed family; it goes in the ADR")
	cmd.Flags().StringVar(&repo, "repo", ".", "Repository root")
	_ = cmd.MarkFlagRequired("reason")
	return cmd
}

func newFallbacksCmd() *cobra.Command {
	var (
		repo, inputs  string
		write, asJSON bool
	)
	cmd := &cobra.Command{
		Use:   "fallbacks <journal>...",
		Short: "Sort what the generated front door handed back to the original",
		Long: `Reads the fallback journals a generated front door wrote (set ` + "`GO_ANYTHING_FALLBACK_JOURNAL`" + ` to a
file when running it) and sorts each distinct command line or request: refused by the original
(counted, not blocking), already recorded, explained by the registry, or outside the registry. A
journal with a bad line is refused whole, with every fault and its file:line.

--write stores the entries outside the registry in ` + standing.FallbacksFile + `, where ` + "`app lift`" + ` stops on them
until a case is recorded, the registry explains them, or ` + "`waive`" + ` lifts them; that file holds command
lines as typed, so review it before committing. --inputs writes the lines ` + "`app record --inputs`" + ` reads
for the entries outside the registry and for the explained ones a case would cover; a stdin or a
body is never in the journal, so such an entry is listed to be completed by hand.`,
		Args: cobra.MinimumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			report, err := standing.RunFallbacks(standing.FallbacksOptions{Repo: repo, Journals: args, Write: write, Inputs: inputs})
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			if asJSON {
				var buf bytes.Buffer
				enc := json.NewEncoder(&buf)
				enc.SetEscapeHTML(false)
				enc.SetIndent("", "  ")
				if err := enc.Encode(report); err != nil {
					return err
				}
				_, err = out.Write(buf.Bytes())
				return err
			}
			_, err = fmt.Fprint(out, standing.FallbacksText(report))
			return err
		},
	}
	f := cmd.Flags()
	f.StringVar(&repo, "repo", ".", "Repository root")
	f.BoolVar(&write, "write", false, "Store the entries outside the registry in "+standing.FallbacksFile)
	f.StringVar(&inputs, "inputs", "", "Write `app record --inputs` lines to this file")
	f.BoolVar(&asJSON, "json", false, "Print the machine-readable report (schema `"+standing.FallbacksSchema+"`)")
	return cmd
}
