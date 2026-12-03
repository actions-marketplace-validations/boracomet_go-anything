// Prints the inputs `go-anything record --inputs` reads for ms: one call per line.
//
// The parameter types are `any` (the package is plain JavaScript), so `record`'s own generator
// cannot know that val is a string such as "2 days" or a number. These are the calls the readme
// makes, every unit and its spellings, numbers on both sides of every formatting boundary
// (including 0, -0, negatives, the 1.5 boundary of the long form, 2^53, 1e21, the smallest
// subnormal and the largest double), the `{long: true}` option and the values that make the
// function throw, with `JSON.stringify`'s own text in the message.
//
//     node gen_inputs.mjs > inputs.jsonl

// NaN, the infinities, -0 and undefined are not JSON: they cross as the markers docs/wire.md
// lists.
function wire(value) {
  if (typeof value === "number") {
    if (Number.isNaN(value)) return { $num: "NaN" };
    if (value === Infinity) return { $num: "Infinity" };
    if (value === -Infinity) return { $num: "-Infinity" };
    if (Object.is(value, -0)) return { $num: "-0" };
    return value;
  }
  if (Array.isArray(value)) return value.map(wire);
  if (value && typeof value === "object") {
    const out = {};
    for (const [k, v] of Object.entries(value)) out[k] = wire(v);
    return out;
  }
  return value;
}

function emit(args) {
  console.log(JSON.stringify({ fn: "ms", args: args.map(wire) }));
}

const UNITS = [
  "milliseconds", "millisecond", "msecs", "msec", "ms",
  "seconds", "second", "secs", "sec", "s",
  "minutes", "minute", "mins", "min", "m",
  "hours", "hour", "hrs", "hr", "h",
  "days", "day", "d",
  "weeks", "week", "w",
  "years", "year", "yrs", "yr", "y",
];
const AMOUNTS = ["1", "2", "0", "0.0", "-0", ".5", "1.5", "2.5", "-1", "-2.5", "10", "-0.5", "100", "1000"];

for (const unit of UNITS) {
  for (const amount of AMOUNTS) {
    emit([amount + unit]);
    emit([amount + " " + unit]);
    emit([amount + "  " + unit]);
  }
  emit(["2 " + unit.toUpperCase()]);
  emit(["2 " + unit[0].toUpperCase() + unit.slice(1)]);
}

// The readme's calls and the strings around them: no unit, spaces, case, signs, what is not a
// number at all, and the 100-character limit counted in UTF-16 units.
const STRINGS = [
  "100", "0", "-0", "0.0", "-100", ".5", "-.5", "2.5", "-2.5", "1.", "-1.", "1e3", "1E3", "0x10",
  "1 h", "1  h", "1   h", " 1h", "1h ", "1\th", "1\nh", "1\u000bh", "1 h", "1 h", "1\u0085h",
  "2 days", "1d", "10h", "2.5 hrs", "2h", "1m", "5s", "1y", "10 hours", "1 minute", "2 minutes",
  "-3 minutes", "", " ", "h", "m", "s", "1x", "1h30m", "1h 30m", "1 30m", "+1h", "--1h", "1..2h",
  "1.2.3h", "1h2", "0h0m0s", "1e3h", "soon", "-", ".", "-.", "١h", "１h", "①h", "1️⃣h", "1H", "1 DAYS",
  "2 Days", "2 DAYS", "2.5 Hrs", "1Millisecond", "1msecs", "1msec", "1milliseconds", "00h",
  "-0.0h", "-.0h", ".0h", "9".repeat(99) + "h", "9".repeat(100) + "h", "1".repeat(101),
  "1".repeat(100), "1".repeat(99) + "h", "1".repeat(98) + " h",
];
for (const text of STRINGS) emit([text]);

// Numbers: every formatting branch of fmtShort and fmtLong, the 1.5 plural boundary, -0, and
// the values that cannot be finitely formatted and throw.
const NUMBERS = [
  0, -0, 1, -1, 5, -5, 999, -999, 1000, -1000, 1001, 1499, -1499, 1500, -1500, 1501, -1501,
  60000, -60000, 89999, 90000, -90000, 3600000, -3600000, 5400000, 86400000, -86400000,
  129599999, 129600000, 604800000, 907200000, 31557600000, 47336400000, 1e15, 1e18, 1e21,
  -1e21, 1e22, 2 ** 53 - 1, 2 ** 53, 2 ** 53 + 1, 9007199254740993, 1023.5, 1024.5, 0.5,
  -0.5, 1.5, -1.5, 2.5, -2.5, 1e-7, 5e-324, 1.7976931348623157e308, 123456789.123,
  0.49999999999999994, -0.49999999999999994, 0.4, -0.4, 60000 * 1.5, 3600000 * 1.5,
  NaN, Infinity, -Infinity,
];
const OPTIONS = [
  undefined, {}, { long: true }, { long: false }, { long: 0 }, { long: 1 }, { long: "" },
  { long: "x" }, { long: [] }, { long: {} }, { long: null }, { long: { a: 1 } }, null, true,
  false, 0, "", "long", [], [1], { Long: true }, { long: true, extra: 1 }, 1, -0,
];
for (const n of NUMBERS) {
  emit([n]);
  for (const options of OPTIONS) {
    if (options === undefined) emit([n]);
    else emit([n, options]);
  }
}

// Values that are not a string or a finite number: each throws with JSON.stringify's text, and
// the objects carry keys that JSON.stringify orders by JavaScript's rule.
const INVALID = [
  true, false, null, [], [1, 2], ["a", 1], [null], [[1], [2]], {}, { a: 1 },
  { zebra: 1, apple: 2, 10: 3, 2: 4, é: 5, Apple: 6 },
  { a: { b: "c" }, z: [{ y: 1 }] }, { "": 1 }, { "01": 1 }, { "4294967294": 1 },
  { "4294967295": 1 }, { "-1": 1 }, { "1.5": 1 }, { "2": "two", "10": "ten" },
  { quote: '"', backslash: "\\", newline: "\n", tab: "\t", control: "\u0001", unicode: "é😀" },
  { $undefined: true }, [1, { $undefined: true }, 2],
  "\u0000", "\u001f", "nul\u0000mid", 'a"b', "a\\b",
];
for (const value of INVALID) {
  emit([value]);
  emit([value, { long: true }]);
}
