package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/spf13/cobra"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/delivery"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// The result budget (rust-anything's `delivery`): `analyze`, `obligations` and `obligations
// --check` with `--json --detail auto|summary` answer with a summary view when the complete
// result is over the budget, and keep the complete result for `result`.
func init() {
	Register(func(root *cobra.Command) { root.AddCommand(newResultCmd()) })
}

// detailUsage is the help of `--detail`, the same on every command that has it.
const detailUsage = "With --json: how much to give. `complete` (the default): everything in one answer. " +
	"`auto`: what the MCP tools do, the complete result when its JSON fits the delivery budget (" +
	"32768 bytes; " + delivery.EnvBudget + " sets it, 0 turns it off), otherwise its summary view with `delivery` " +
	"facts, the complete result being kept 7 days for `" + core.Name + " result`. `summary`: the summary view whatever the size"

// checkDetail refuses a `--detail` that cannot apply, before the command does any work.
func checkDetail(detail string, asJSON bool) error {
	if detail == "" {
		return nil
	}
	if _, err := delivery.ParseDetail(detail); err != nil {
		return fmt.Errorf("invalid value %q for '--detail <DETAIL>' (possible values: %s)", detail, strings.Join(delivery.Details, ", "))
	}
	if !asJSON {
		return fmt.Errorf("--detail applies to the JSON output: add --json")
	}
	return nil
}

// deliverJSON is the JSON a command printed (indented, with a trailing newline) as the caller
// asked to read it: untouched without `--detail` or when it fits, otherwise the summary view.
func deliverJSON(tool string, data []byte, detail string) ([]byte, error) {
	if detail == "" {
		return data, nil
	}
	want, err := delivery.ParseDetail(detail)
	if err != nil {
		return nil, err
	}
	if want == delivery.Complete {
		return data, nil
	}
	complete, err := jsonv.Parse(data)
	if err != nil {
		return nil, fmt.Errorf("the result is not JSON: %w", err)
	}
	got := delivery.Deliver(tool, complete, want, delivery.BudgetFromEnv())
	if jsonv.Equal(got, complete) {
		return data, nil
	}
	return indentJSON(got.String())
}

func indentJSON(compact string) ([]byte, error) {
	var out bytes.Buffer
	if err := json.Indent(&out, []byte(compact), "", "  "); err != nil {
		return nil, err
	}
	out.WriteByte('\n')
	return out.Bytes(), nil
}

// printJSONDelivered prints v as printJSON does, through deliverJSON.
func printJSONDelivered(w io.Writer, tool string, v any, detail string) error {
	var buf bytes.Buffer
	if err := printJSON(&buf, v); err != nil {
		return err
	}
	data, err := deliverJSON(tool, buf.Bytes(), detail)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// printResultError writes err as a go-anything/error@1 envelope; `result_not_kept` says there is no
// kept result (never kept, expired, or changed), as the MCP `result` tool does.
func printResultError(w io.Writer, err error) {
	code := errorCode(err)
	if strings.Contains(err.Error(), "no kept result") {
		code = "result_not_kept"
	}
	data, merr := json.Marshal(map[string]any{
		"schema": core.Name + "/error@1",
		"error":  map[string]string{"code": code, "message": err.Error()},
	})
	if merr == nil {
		fmt.Fprintln(w, string(data))
	}
}

func newResultCmd() *cobra.Command {
	var (
		pointer string
		matches []string
		offset  int
		limit   int
	)
	cmd := &cobra.Command{
		Use:   "result <id>",
		Short: "Read a part of a result that was too large to give whole",
		Long: `Reads a part of a result that was too large to give whole: ` + "`analyze`, `obligations` and\n`obligations --check`" + ` with --json --detail summary or auto keep the complete result (7 days, in the
user cache) and print its id as delivery.result_id. Prints JSON.

` + "`" + core.Name + ` result <id> --pointer /obligations --match family=flag` + "`",
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) (err error) {
			// `result` always answers in JSON, so its errors are the error envelope on stdout too
			// (upstream #1975); the error still goes back to Execute, which says it on stderr.
			defer func() {
				if err != nil {
					printResultError(cmd.OutOrStdout(), err)
				}
			}()
			sel := delivery.Selection{ID: args[0], Pointer: pointer, Offset: offset}
			if cmd.Flags().Changed("limit") {
				if limit < 1 {
					return fmt.Errorf("invalid value '%d' for '--limit <LIMIT>': %d is not in 1..", limit, limit)
				}
				sel.Limit = limit
			}
			if offset < 0 {
				return fmt.Errorf("invalid value '%d' for '--offset <OFFSET>': must not be negative", offset)
			}
			for _, text := range matches {
				m, err := delivery.ParseMatch(text)
				if err != nil {
					return fmt.Errorf("invalid value '%s' for '--match <FIELD=VALUE>': %w", text, err)
				}
				sel.Matches = append(sel.Matches, m)
			}
			part, err := delivery.Select(sel, delivery.BudgetFromEnv())
			if err != nil {
				return err
			}
			data, err := indentJSON(part.String())
			if err != nil {
				return err
			}
			_, err = cmd.OutOrStdout().Write(data)
			return err
		},
	}
	f := cmd.Flags()
	f.StringVar(&pointer, "pointer", "", "JSON pointer (RFC 6901) into the result, such as `/units/12`; the whole result when omitted. Every item of a summary list carries its own as `at`")
	f.StringArrayVar(&matches, "match", nil, "Keep the items of the selected list whose field has this value: `field=value`, the value read as JSON when it is a number, a boolean, null or a quoted string. Repeatable")
	f.IntVar(&offset, "offset", 0, "The first item of the list to give (after --match): the previous answer's `next_offset`")
	f.IntVar(&limit, "limit", 0, "At most this many items, fewer when the delivery budget is reached first")
	return cmd
}
