package profile

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/lang/ruby"
)

func init() { Profilers.Register(core.LangRuby, rubyProfiler{}) }

// rubyProfiler loads a call tracer into any Ruby command through RUBYOPT (rust-anything's Ruby
// profiler): every method call on the main thread, timed inclusive and self, with its callers,
// written as cProfile-like entries at exit.
type rubyProfiler struct{}

func (rubyProfiler) Run(ctx context.Context, root string, command []string, work string) (map[key]*acc, float64, float64, error) {
	tracer := filepath.Join(work, "go_anything_profile.rb")
	if err := os.WriteFile(tracer, []byte(rubyTracer), 0o644); err != nil {
		return nil, 0, 0, err
	}
	out := filepath.Join(work, "profile.json")
	rubyopt := strings.TrimSpace(os.Getenv("RUBYOPT") + " -r" + tracer)
	env := append(os.Environ(), "RUBYOPT="+rubyopt, "GO_ANYTHING_PROFILE_OUT="+out)
	took, err := runWorkload(ctx, root, command, env)
	if err != nil {
		return nil, 0, 0, err
	}
	data, err := os.ReadFile(out)
	if err != nil {
		return nil, 0, 0, fmt.Errorf("the Ruby tracer wrote nothing: is the workload a Ruby process? %w", err)
	}
	var entries []entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, 0, 0, fmt.Errorf("reading the Ruby tracer's output: %w", err)
	}
	functions, unowned := ingestEntries(root, entries)
	return functions, unowned, float64(took.Microseconds()) / 1000, nil
}

func (rubyProfiler) Note() string {
	return "Ruby is profiled with a call tracer, which slows call-heavy code several times: the times are " +
		"of the traced run, and a function with many small calls looks hotter than it is."
}

// SpawnCalls: the Ruby profiler does not tell waits apart, as rust-anything's does not.
func (rubyProfiler) SpawnCalls(string, string) []spawnCall { return nil }

func (rubyProfiler) Functions(file string, data []byte) []lang.Fn {
	return ruby.FileExports(file, data)
}

func (rubyProfiler) Compiled(string) []Compiled { return nil }

const rubyTracer = `require "json"

module GoAnythingProfile
  STATS = Hash.new { |h, k| h[k] = { calls: 0, self: 0.0, total: 0.0, callers: Hash.new { |c, ck| c[ck] = [0, 0.0] } } }
  STACK = []
  ACTIVE = Hash.new(0)
  MAIN = Thread.current
  TRACE = TracePoint.new(:call, :return) do |tp|
    next unless Thread.current == MAIN

    now = Process.clock_gettime(Process::CLOCK_MONOTONIC)
    if tp.event == :call
      path = tp.path
      path = File.expand_path(path) unless path.start_with?("<")
      key = [path, tp.lineno, tp.method_id.to_s]
      ACTIVE[key] += 1
      STACK << [key, now, 0.0]
    elsif (frame = STACK.pop)
      key, start, child = frame
      elapsed = now - start
      ACTIVE[key] -= 1
      outer = ACTIVE[key].zero?
      s = STATS[key]
      s[:calls] += 1
      s[:self] += elapsed - child
      s[:total] += elapsed if outer
      if (parent = STACK.last)
        parent[2] += elapsed
        c = s[:callers][parent[0]]
        c[0] += 1
        c[1] += elapsed if outer
      end
    end
  end
  TRACE.enable

  at_exit do
    TRACE.disable
    out = STATS.map do |(file, line, name), s|
      { file: file, line: line, name: name, calls: s[:calls], self: s[:self] * 1000, total: s[:total] * 1000,
        callers: s[:callers].map { |(f, l, n), (calls, total)| { file: f, line: l, name: n, calls: calls, total: total * 1000 } } }
    end
    File.write(ENV.fetch("GO_ANYTHING_PROFILE_OUT"), JSON.generate(out))
  end
end
`
