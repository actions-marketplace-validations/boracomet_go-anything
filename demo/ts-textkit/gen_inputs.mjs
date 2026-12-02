// Prints the inputs `go-anything record --inputs` reads for textkit: one call per line.
//
// `record` generates inputs from the parameter types, which is enough for a string or a number
// but not for a format: it cannot guess that parseDuration reads "1h30m". These are the calls a
// caller would make, plus the edges of each function: compatibility characters that NFKD takes
// apart, cuts that land inside a surrogate pair, sizes that sit exactly on a rounding tie, and
// every kind of space JavaScript's \s matches.
//
//     node gen_inputs.mjs > inputs.jsonl

// NaN and the infinities are not JSON: they cross as the markers docs/wire.md lists.
function wire(value) {
  if (typeof value === "number" && Number.isNaN(value)) return { $num: "NaN" };
  if (value === Infinity) return { $num: "Infinity" };
  if (value === -Infinity) return { $num: "-Infinity" };
  if (Object.is(value, -0)) return { $num: "-0" };
  return value;
}

function emit(fn, ...args) {
  console.log(JSON.stringify({ fn, args: args.map(wire) }));
}

const SLUGS = [
  "Hello, World!", "  Crème brûlée  ", "!!!", "", " ", "---", "a--b", "A_B c", "already-a-slug", "MiXeD CaSe 123",
  "İstanbul", "ΟΔΟΣ", "straße", "ẞ", "ﬁnal ﬂight", "Ａ１ ｆｕｌｌｗｉｄｔｈ", "ⅷ ½ ¾", "école", "Ångström",
  "x² + y³", "① ② ③", "㎏ ㎞ ℃", "wait…", "Æther ø ı ł", "K elvin", "ǅ ǆ Ǆ", "日本語のテキスト", "naïve café déjà vu",
  "tab\tand\nnewline", "😀 emoji 👍🏽 mix", "à́̂b", "ͅͅx", "Ω ω ohm Ω", "№ 5 ™ ℠", "ﷺ", "٣ ३ 3",
  "ŉ ǰ ΐ", "C++ & C#", "50% off!", "under_score", "dot.separated.words", "trailing-", "-leading", "ß", "İ", "ı",
];
for (const text of SLUGS) emit("slugify", text);

const TEXTS = [
  "", "a", "abc", "short", "The quick brown fox", "ends with space   and more", "a😀b😀c", "😀😀😀😀", "x   yz",
  "tab\t\t\tend", "line\n\nbreak", "bom﻿﻿end", "日本語のテキスト", "ééé", "a　  b", "👍🏽👍🏽",
  "nel\u0085\u0085x", "mong᠎᠎x", "   ", "a b c d e f g",
];
const MAXES = [1, 2, 3, 4, 5, 6, 7, 10, 19, 20, 100, 0, -1, 1.5, 2.0000001, NaN, Infinity, -Infinity, 1e21, 2 ** 53, -0, 0.5, 1e-7];
for (const text of TEXTS) for (const max of MAXES) emit("truncate", text, max);

const SIZES = [
  0, 1, 512, 1023, 1024, 1025, 1088, 1152, 1536, 2560, 3584, 1048575, 1048576, 1073741824, 1099511627776,
  1125899906842624, 1e15, 1e18, 1e21, 1e22, 1e24, 1e30, 1e300, Number.MAX_VALUE, 0.5, 1023.9999, 1e-7, 123456789.123,
  5e-324, -0, 1.5, 1e21 + 1e6, 999.5, 1e6, 1.2345e-6, 123456789012345680000, 1024 * 1.005, 1024 * 2.675, 1024 * 1.45,
  -1, -1024, NaN, Infinity, -Infinity, -1e-7,
];
const DECIMALS = [0, 1, 2, 3, 10, 20, 21, 50, 100, 101, -1, 1.5, 2.9, NaN, Infinity, -Infinity, -0.5, -0, 1e21];
for (const size of SIZES) {
  emit("formatBytes", size);
  for (const decimals of DECIMALS) emit("formatBytes", size, decimals);
}

const DURATIONS = [
  "1h", "30m", "45s", "1h30m", "1h30m15s", " 1h 30m 15s ", "1h  5s", "59m59s", "60m", "1h60s", "0h0m0s", "", "   ", "h", "1",
  "1x", "1h1h", "1m1h", "1s1m", "01h02m03s", "999999999999999999999999h", "9".repeat(400) + "h", "9".repeat(400) + "s",
  " 1h﻿", "1h\n30m", "１h", "1H", "1h30", "1.5h", "-1h", "+1h", "1h 30m\t", " 1s", "1h\u000b2m", "1h\u00852m",
  "1h᠎2m", "1h　2m", "1h 2m 3s", "1h75m", "soon", "0s", "00000000001s", "1h 2m 3s 4s", "h1", "m", "s",
  "1 h", "1h30m15", "٣h", "1h\r\n2m", "\t\n\u000b\u000c\r 5m", "5m ", "5m  ", "5m​", "5m ", "5m ",
  "2h59m59s", "24h", "100000000000000000000m", "59s", "60s", "9007199254740993h",
];
for (const text of DURATIONS) emit("parseDuration", text);
