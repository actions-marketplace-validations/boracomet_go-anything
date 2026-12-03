# go-anything's Ruby driver: runs calls on the original or on the Go port (through its wrapper,
# ruby/<name>.rb) and writes what each did, one JSON line per call, to file descriptor 3.
#
#   ruby driver.rb <inputs.json> original
#   ruby driver.rb <inputs.json> port <wrapper.rb>
#   ruby driver.rb <inputs.json> bench <wrapper.rb> <min_ms>
#
# inputs.json is {"sources": [unit files], "cases": [{"fn", "module", "args", "kwargs"}]}. Before a
# call it writes {"start": i}; after it {"i": i, "ok" | "error" + "error_type", "args_after",
# "kwargs_after", "stdout", "now"}. Values use the record codec (go-anything's docs/wire.md), with
# rust-anything's Ruby markers: {"$sym": name}, {"$hash": [[k, v], ..]}. Written by go-anything; it
# is rust-anything's DRIVER_RB with the comparison moved to Go.
require "json"
require "stringio"

OUT = IO.new(3, "w")
OUT.sync = true
BIG = 2**53

def enc(v)
  case v
  when Float
    return { "$num" => "NaN" } if v.nan?
    return { "$num" => v.positive? ? "Infinity" : "-Infinity" } if v.infinite?
    return { "$num" => "-0" } if v.zero? && (1.0 / v).negative?

    v
  when Integer then v.abs > BIG ? { "$int" => v.to_s } : v
  when String, true, false, nil then v
  when Symbol then { "$sym" => v.to_s }
  when Array then v.map { |x| enc(x) }
  when Hash
    if v.keys.all? { |k| k.is_a?(String) }
      v.to_h { |k, x| [k, enc(x)] }
    else
      { "$hash" => v.map { |k, x| [enc(k), enc(x)] } }
    end
  else
    { "$object" => v.class.name, "value" => v.respond_to?(:to_h) ? enc(v.to_h) : v.inspect }
  end
end

def dec(v)
  case v
  when Array then v.map { |x| dec(x) }
  when Hash
    if v.size == 1 && v.key?("$num")
      { "NaN" => Float::NAN, "Infinity" => Float::INFINITY, "-Infinity" => -Float::INFINITY, "-0" => -0.0 }.fetch(v["$num"])
    elsif v.size == 1 && v.key?("$undefined")
      nil
    elsif v.size == 1 && v.key?("$int")
      Integer(v["$int"])
    elsif v.size == 1 && v.key?("$float")
      Float(v["$float"])
    elsif v.size == 1 && v.key?("$sym")
      v["$sym"].to_sym
    elsif v.size == 1 && v.key?("$hash")
      v["$hash"].to_h { |k, x| [dec(k), dec(x)] }
    else
      v.to_h { |k, x| [k, dec(x)] }
    end
  else v
  end
end

def emit(line)
  OUT.write(JSON.generate(line) + "\n")
rescue JSON::GeneratorError, Encoding::UndefinedConversionError, EncodingError
  # A result JSON cannot hold (a binary String): the case cannot be recorded. Ending the process
  # leaves it out, with the reason, as an input the original ended the run on.
  warn "go-anything: a result is not text JSON can hold"
  exit!(3)
end

inputs_path, side, wrapper, min_ms = ARGV
inputs = JSON.parse(File.read(inputs_path))
(inputs["sources"] || []).uniq.each { |f| require File.expand_path(f) }

# The module each function is a module function of: the one whose method of that name is defined
# in the case's file. Found before the wrapper is loaded, which redefines the same methods.
TARGETS = {}
def target(name, file)
  TARGETS.fetch([name, file]) do
    found = nil
    # A recorded function the manifest no longer has comes with no file: it has no target.
    if file.is_a?(String) && File.exist?(file)
      real = File.realpath(file)
      ObjectSpace.each_object(Module) do |m|
        next unless m.respond_to?(name)

        loc = m.method(name).source_location
        next unless loc && File.exist?(loc[0]) && File.realpath(loc[0]) == real

        found = m
        break
      end
    end
    TARGETS[[name, file]] = found
  end
end

cases = inputs["cases"]
cases.each { |c| target(c["fn"], c["module"]) }
originals = cases.to_h { |c| m = target(c["fn"], c["module"]); [c["fn"], m&.method(c["fn"])] }
load File.expand_path(wrapper) if %w[port bench].include?(side)

# The arguments of a case: trailing left-out ones dropped so Ruby's defaults apply (a required
# parameter always gets its argument, `nil` for undefined), keyword arguments by symbol.
def args_of(c, method)
  raw = (c["args"] || []).dup
  required = method.parameters.count { |kind, _| kind == :req }
  raw.pop while raw.size > required && raw.last == { "$undefined" => true }
  [dec(raw), dec(c["kwargs"] || {}).transform_keys(&:to_sym)]
end

def run(c, method)
  return { "missing" => true } if method.nil?

  args, kwargs = args_of(c, method)
  before = [enc(args).inspect, enc(kwargs).inspect]
  buffer = StringIO.new
  saved = $stdout
  begin
    $stdout = buffer
    result = { "ok" => enc(method.call(*args, **kwargs)) }
  rescue SystemExit, Interrupt
    raise
  rescue Exception => e # rubocop:disable Lint/RescueException
    result = { "error" => e.message.to_s, "error_type" => e.class.name.to_s }
  ensure
    $stdout = saved
  end
  after = [enc(args), enc(kwargs)]
  result["args_after"] = after[0] if after[0].inspect != before[0]
  result["kwargs_after"] = after[1] if after[1].inspect != before[1]
  result["stdout"] = buffer.string unless buffer.string.empty?
  result["now"] = { "args_after" => after[0], "kwargs_after" => after[1] }
  result
end

if side == "bench"
  rows = []
  cases.group_by { |c| c["fn"] }.each do |name, list|
    port = target(name, list[0]["module"])&.method(name)
    orig = originals[name]
    next if port.nil? || orig.nil?

    prepared = list.map { |c| args_of(c, orig) }
    timed = lambda do |m|
      once = -> { prepared.each { |a, k| begin; m.call(*a, **k); rescue StandardError, GoPanic; nil; end } }
      saved = $stdout
      $stdout = StringIO.new
      once.call
      passes = 0
      start = Process.clock_gettime(Process::CLOCK_MONOTONIC)
      loop do
        once.call
        passes += 1
        elapsed = Process.clock_gettime(Process::CLOCK_MONOTONIC) - start
        break elapsed * 1e9 / (passes * list.size) if elapsed * 1000 >= min_ms.to_i
      end
    ensure
      $stdout = saved
    end
    o = timed.call(orig)
    g = timed.call(port)
    rows << { "fn" => name, "cases" => list.size, "original_ns" => o, "go_ns" => g, "speedup" => o / g }
  end
  emit({ "rows" => rows })
  exit 0
end

cases.each_with_index do |c, index|
  method = target(c["fn"], c["module"])&.method(c["fn"])
  method = originals[c["fn"]] if side == "original"
  emit({ "start" => index })
  result = run(c, method)
  result["i"] = index
  emit(result)
end
