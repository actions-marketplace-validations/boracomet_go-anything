// Command bench times cli.Run in process on input cases, as bench/inprocess-node.mjs times
// ESLint's cli.execute: bench <inputs.jsonl> <names.txt> [runs]. One warm-up pass over all
// cases, then each case `runs` times (default 20); the median per case is kept and written to
// inprocess-go.tsv beside names.txt.
package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"eslintgo/cli"
)

type input struct {
	Name  string   `json:"name"`
	Args  []string `json:"args"`
	Stdin string   `json:"stdin"`
}

func main() {
	if len(os.Args) < 3 {
		fmt.Fprintln(os.Stderr, "usage: bench <inputs.jsonl> <names.txt> [runs]")
		os.Exit(2)
	}
	runs := 20
	if len(os.Args) > 3 {
		runs, _ = strconv.Atoi(os.Args[3])
	}
	names, err := os.ReadFile(os.Args[2])
	if err != nil {
		panic(err)
	}
	wanted := map[string]bool{}
	for _, n := range strings.Split(string(names), "\n") {
		if n != "" {
			wanted[n] = true
		}
	}
	f, err := os.Open(os.Args[1])
	if err != nil {
		panic(err)
	}
	var cases []input
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1<<20), 1<<28)
	for sc.Scan() {
		var in input
		if err := json.Unmarshal(sc.Bytes(), &in); err != nil {
			panic(err)
		}
		if wanted[in.Name] {
			cases = append(cases, in)
		}
	}
	cwd, _ := os.Getwd()
	for _, c := range cases {
		if _, err := cli.Run(c.Args, c.Stdin, cwd); err != nil {
			fmt.Fprintf(os.Stderr, "%s: not answered by the port: %v\n", c.Name, err)
			os.Exit(1)
		}
	}
	var total float64
	var lines []string
	for _, c := range cases {
		ts := make([]float64, runs)
		for i := range ts {
			t := time.Now()
			cli.Run(c.Args, c.Stdin, cwd)
			ts[i] = float64(time.Since(t).Nanoseconds()) / 1e6
		}
		sort.Float64s(ts)
		m := ts[len(ts)/2]
		total += m
		lines = append(lines, fmt.Sprintf("%s\t%.3f", c.Name, m))
	}
	out := filepath.Join(filepath.Dir(os.Args[2]), "inprocess-go.tsv")
	os.WriteFile(out, []byte(strings.Join(lines, "\n")+"\n"), 0o644)
	fmt.Printf("%d cases, median of %d, total %.0f ms\n", len(cases), runs, total)
}
