"""Writes inputs/<module>.jsonl for every port module of the ffmpeg demo: the vectors of
libavutil's own tests where they apply (the base64, avstring, CRC, MD5, SHA, murmur3 and rational
tests), plus edge cases: integer limits, invalid rounding modes, buffers one byte too small and
prefilled with 0xff, non-ASCII bytes, every hash input fed at several chunk sizes. Seeded, so the
files are the same on every run. Written for go-anything's ffmpeg demo.

Run from the demo folder: python3 -I scripts/inputs.py
"""
import json
import math
import os
import random
import struct

R = random.Random(20261203)
I32_MIN, I32_MAX = -(2**31), 2**31 - 1
I64_MIN, I64_MAX = -(2**63), 2**63 - 1
OUT = {}


def big(v):
    """An integer beyond 2^53 crosses JSON as {"$int": "..."}."""
    return v if -(2**53) <= v <= 2**53 else {"$int": str(v)}


def flt(v):
    if math.isnan(v):
        return {"$num": "NaN"}
    if math.isinf(v):
        return {"$num": "Infinity" if v > 0 else "-Infinity"}
    if v == 0 and math.copysign(1, v) < 0:
        return {"$num": "-0"}
    return {"$float": repr(v)} if v.is_integer() else v


def bts(b):
    return {"$bytes": list(b)}


def add(module, fn, *args):
    OUT.setdefault(module, []).append({"fn": fn, "args": list(args)})


def u64(v):
    """A uint64_t above 2^63 is passed as its int64 bits."""
    v &= 2**64 - 1
    return v - 2**64 if v >= 2**63 else v


# ---- mathematics.c -------------------------------------------------------------------------
M = "mathematics-go"
ints = [0, 1, -1, 2, -2, 3, 6, 12, 18, 35, 64, -64, 1000, 1001, 30000, 90000, 1000000007,
        600851475143, 3 << 40, 1 << 62, -(1 << 62), I32_MAX, I32_MIN, 2**31, I64_MAX, I64_MIN,
        I64_MAX - 1, I64_MIN + 1]
for a in ints:
    for b in ints:
        add(M, "av_gcd", big(a), big(b))
for _ in range(400):
    add(M, "av_gcd", big(R.randrange(-2**40, 2**40)), big(R.randrange(-2**40, 2**40)))
rs_a = [0, 1, -1, 7, -7, 1000, -1000, 123456789, -123456789, I32_MAX, I32_MAX + 1, 1 << 40,
        -(1 << 40), 9007199254740993, I64_MAX, I64_MIN, I64_MAX - 1, I64_MIN + 1]
rs_b = [0, 1, 3, 1001, 90000, I32_MAX, I32_MAX + 1, 1 << 40, I64_MAX, -1]
rs_c = [0, -1, 1, 2, 3, 1000, 48000, I32_MAX, I32_MAX + 1, 1 << 40, I64_MAX]
rnds = [0, 1, 2, 3, 4, 5, 6, -1, 8192, 8193, 8194, 8195, 8196, 8197, 8198]
for a in rs_a:
    for b in rs_b:
        for c in rs_c:
            for rnd in rnds:
                if R.random() < 0.35 or rnd in (0, 5, 8197):
                    add(M, "av_rescale_rnd", big(a), big(b), big(c), rnd)
            add(M, "av_rescale", big(a), big(b), big(c))
for _ in range(1500):
    a = R.choice([R.randrange(-2**62, 2**62), R.randrange(-10**6, 10**6)])
    b = R.choice([R.randrange(0, 2**62), R.randrange(0, 10**6)])
    c = R.choice([R.randrange(1, 2**62), R.randrange(1, 10**6)])
    add(M, "av_rescale_rnd", big(a), big(b), big(c), R.choice(rnds))
mods = [1, 2, 4, 16, 256, 1 << 31, 1 << 32, 1 << 33, 1 << 63, 0, 3, 1000]
for a in [0, 1, 5, 255, 256, 1 << 32, (1 << 63) + 5, 2**64 - 1, 1 << 62]:
    for b in [0, 1, 6, 300, 1 << 32, 2**64 - 1, 1 << 63]:
        for m in mods:
            add(M, "av_compare_mod", big(u64(a)), big(u64(b)), big(u64(m)))
bess = [0.0, -0.0, 1e-300, 5e-324, 0.5, 1.0, -1.0, 2.5, 7.0, 14.999999, 15.0, 15.000001, 20.0,
        50.0, 100.0, 700.0, 709.0, 713.0, 720.0, 1e10, float("inf"), float("-inf"), float("nan")]
for x in bess:
    add(M, "av_bessel_i0", flt(x))
for _ in range(600):
    add(M, "av_bessel_i0", flt(R.choice([R.uniform(-15, 15), R.uniform(-60, 60), R.uniform(15, 700)])))

# ---- base64.c ------------------------------------------------------------------------------
B = "base64-go"
W = "base64-wrap-go"
b64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"


def encode(data):
    out = []
    for i in range(0, len(data), 3):
        chunk = data[i:i + 3]
        n = int.from_bytes(chunk + b"\0" * (3 - len(chunk)), "big")
        s = "".join(b64[(n >> s) & 63] for s in (18, 12, 6, 0))
        out.append(s[:len(chunk) + 1] + "=" * (3 - len(chunk)))
    return "".join(out)


# libavutil/tests/base64.c's vectors.
datas = [b"", b"1", b"22", b"333", b"4444", b"55555", b"666666", b"abc:def", b"\xff\xfe\x00\x01",
         bytes(range(256))]
datas += [bytes(R.randrange(256) for _ in range(n)) for n in list(range(1, 40)) + [63, 64, 65, 100, 255]]
encs = [encode(d) for d in datas]
encs += ["Zm9v", "Zm9vYg", "Zm9vYg=", "Zm9vYg==", "Zm9vYmE=", "Zm9v YmE=", "Zm9v\nYmE=", "Zm9v*mE=",
         "=", "==", "A", "AB", "ABC", "ABCD", "ABCD=", "AB=D", "Z\xe9==", "////", "++++", "TWFu",
         "YW55IGNhcm5hbCBwbGVhc3VyZS4", "YW55IGNhcm5hbCBwbGVhc3VyZQ==", "aGVsbG8gd29ybGQ!",
         "aGVsbG8=d29ybGQ=", "-_-_", "QUJD\x00RUZH"]
for e in encs:
    raw = e.encode("latin-1")
    need = len(raw) * 3 // 4
    for size in sorted({0, 1, 2, 3, 4, 5, need - 2, need - 1, need, need + 1, need + 3}):
        if size < 0:
            continue
        add(B, "av_base64_decode", bts(b"\xff" * size), bts(raw.split(b"\0")[0]))
for d in datas:
    need = (len(d) + 2) // 3 * 4 + 1
    for size in sorted({need - 1, need, need + 2, 1}):
        if size < 0:
            continue
        add(W, "goany_base64_encode", bts(b"\xff" * size), bts(d))

# ---- avstring.c ----------------------------------------------------------------------------
A = "avstring-go"
AW = "avstring-wrap-go"
words = ["", "a", "A", "abc", "ABC", "aBc", "abd", "ab", "abcd", "foo", "FOO", "foobar", "Foo Bar",
         "z", "[", "@", "`", "{", "\xe9t\xe9", "\xc9T\xc9", "\x7f", "\x80", "\xff", "mov,mp4",
         "hello world", "HELLO WORLD", "0123", "a\tb"]
wb = [w.encode("latin-1") for w in words]
for a in wb:
    for b in wb:
        add(A, "av_strcasecmp", bts(a), bts(b))
        for n in (0, 1, 2, 3, 100):
            if R.random() < 0.4 or n == 3:
                add(A, "av_strncasecmp", bts(a), bts(b), n)
        add(AW, "goany_strstart", bts(a), bts(b), -7)
        add(AW, "goany_stristart", bts(a), bts(b), -7)
        add(AW, "goany_stristr", bts(a), bts(b))
hay = [b"", b"a", b"abc", b"abcabc", b"Hello World", b"aaaaab", b"needle in a haystack", b"\xff\xfe\xff"]
needles = [b"", b"a", b"b", b"c", b"bc", b"abc", b"World", b"world", b"aab", b"hay", b"\xfe", b"zz"]
for h in hay:
    for nd in needles:
        for limit in range(0, len(h) + 1):
            add(AW, "goany_strnstr", bts(h), bts(nd), limit)
        add(AW, "goany_stristr", bts(h), bts(nd))
srcs = [b"", b"a", b"abc", b"hello world", b"\xe9\xff", bytes(range(1, 40))]
for s in srcs:
    for size in range(0, len(s) + 3):
        add(A, "av_strlcpy", bts(b"\xff" * size), bts(s))
for d in [b"", b"x", b"abc", b"hello "]:
    for s in [b"", b"a", b"world", b"0123456789"]:
        for size in range(len(d) + 1, len(d) + len(s) + 3):
            buf = (d + b"\0" + b"\xff" * size)[:size]
            add(A, "av_strlcat", bts(buf), bts(s))
# av_match_name: libavutil/tests/avstring.c's cases, then more.
names_lists = [b"", b"foo", b"foo,bar", b"bar,foo", b"-foo", b"-foo,foo", b"foo,-foo", b"ALL",
               b"ALL,-foo", b"-foo,ALL", b"FOO", b"fo", b"foobar", b"mov,mp4,m4a,3gp,3g2,mj2",
               b",", b",,foo", b"foo,", b"al", b"ALLx", b"-"]
for name in [b"", b"foo", b"FOO", b"bar", b"fo", b"foobar", b"mp4", b"mj2", b"x", b"ALL", b"al"]:
    for nl in names_lists:
        add(A, "av_match_name", bts(name), bts(nl))
lists = [b"", b"a", b"a,b,c", b"foo,bar", b"bar,foo", b"aa,a", b"a|b|c", b",a", b"a,", b"ab,abc"]
for name in [b"", b"a", b"b", b"c", b"foo", b"bar", b"ab", b"abc", b"a,b", b"x,c", b"aa", b"a|c", b","]:
    for li in lists:
        for sep in (ord(","), ord("|"), ord("a"), -1):
            add(A, "av_match_list", bts(name), bts(li), sep)

# ---- parseutils.c --------------------------------------------------------------------------
P = "parseutils-go"
sizes = ["ntsc", "pal", "qntsc", "qpal", "sntsc", "spal", "film", "ntsc-film", "sqcif", "qcif",
         "cif", "4cif", "16cif", "qqvga", "qvga", "vga", "svga", "xga", "uxga", "qxga", "sxga",
         "qsxga", "hsxga", "wvga", "wxga", "wsxga", "wuxga", "woxga", "wqhd", "wqsxga", "wquxga",
         "whsxga", "whuxga", "cga", "ega", "hd480", "hd720", "hd1080", "quadhd", "2k", "2kdci",
         "2kflat", "2kscope", "4k", "4kdci", "4kflat", "4kscope", "nhd", "hqvga", "wqvga",
         "fwqvga", "hvga", "qhd", "uhd2160", "uhd4320", "HD720", "", "x", "1x1", "320x240",
         "320X240", "320*240", "320x240x", "320x240foo", "320x", "x240", "-1x5", "5x-1", "0x0",
         "0x5", " 640x480", "640x 480", "+640x+480", "0640x0480", "2147483647x2147483647",
         "2147483648x1", "4294967297x1", "99999999999999999999x1", "1x99999999999999999999",
         "12345678901x3", "0x10x20", "\t7\nx\v8", "1e3x2", "abcdefg", "1920x1080", "16x9",
         "7680x4320", "hd7200", "vga ", "1x2\xe9", "-0x5", "5"]
for s in sizes:
    add(P, "av_parse_video_size", -3, -3, bts(s.encode("latin-1")))
infos = [b"", b"?", b"?foo=bar", b"foo=bar", b"?a=1&b=2&c=3", b"?a=1&a=2", b"?name=hello+world",
         b"?tag", b"?tag&x=1", b"?=v", b"?x=&tag=", b"?tag=" + b"v" * 40, b"?" + b"t" * 130 + b"=1",
         b"?" + b"t" * 127 + b"=1", b"&&tag=ok", b"?tag=a=b", b"?TAG=up", b"?tag=\xe9\xff"]
for info in infos:
    for tag in [b"", b"tag", b"foo", b"a", b"b", b"c", b"x", b"name", b"t" * 127, b"TAG"]:
        for size in (1, 2, 5, 64):
            if size == 64 or R.random() < 0.5:
                add(P, "av_find_info_tag", bts(b"\xff" * size), bts(tag), bts(info))

# ---- rational.c and mathematics.c's AVRational functions -----------------------------------
Q = "rational-wrap-go"
terms = [0, 1, -1, 2, -2, 3, 7, 25, 1001, 30000, 48000, 90000, I32_MAX, I32_MIN, I32_MAX - 1,
         I32_MIN + 1, 1 << 30, -(1 << 30)]
red_vals = [0, 1, -1, 2, -6, 15, 1001, 30000, 3 << 40, I32_MAX, I32_MIN, 1 << 40, I64_MAX, I64_MIN + 1,
            -(1 << 50), 600851475143]
for a in red_vals:
    for b in red_vals:
        for mx in (0, 1, 255, 65535, I32_MAX, 1 << 40, I64_MAX, -1):
            if R.random() < 0.45 or mx == I32_MAX:
                add(Q, "goany_reduce", 0, 0, big(a), big(b), big(mx))
for _ in range(800):
    add(Q, "goany_reduce", 0, 0, big(R.randrange(-2**40, 2**40)), big(R.randrange(-2**40, 2**40)),
        R.choice([I32_MAX, 1000, 65535, 1 << 20]))
pairs = [(n, d) for n in terms for d in terms]
for fn in ("goany_mul_q", "goany_div_q", "goany_add_q", "goany_sub_q"):
    for _ in range(1800):
        b, c = R.choice(pairs), R.choice(pairs)
        add(Q, fn, b[0], b[1], c[0], c[1], 0, 0)
    for _ in range(300):
        add(Q, fn, R.randrange(-1000, 1000), R.randrange(-1000, 1000), R.randrange(-1000, 1000),
            R.randrange(-1000, 1000), 0, 0)
doubles = [0.0, -0.0, 1.0, -1.0, 0.5, 1 / 3, -1 / 3, math.pi, -math.e, 29.97, 30000 / 1001,
           23.976, 59.94, 1e-9, 1e-300, 5e-324, 2.2250738585072014e-308, 1e9, 2147483647.0,
           2147483649.0, 2147483650.0, 2147483651.0, 1e15, -1e15, float("inf"), float("-inf"),
           float("nan"), 0.1, 0.2, 16 / 9, 4 / 3, 1.0000001]
for d in doubles:
    for mx in (1, 2, 100, 255, 1001, 65535, 1 << 26, I32_MAX, 0, -1):
        add(Q, "goany_d2q", flt(d), mx, 0, 0)
for _ in range(600):
    add(Q, "goany_d2q", flt(R.uniform(-1e6, 1e6) * R.choice([1, 1e-6, 1e-3])), R.choice([100, 65535, I32_MAX]), 0, 0)
for _ in range(2500):
    q, q1, q2 = R.choice(pairs), R.choice(pairs), R.choice(pairs)
    add(Q, "goany_nearer_q", q[0], q[1], q1[0], q1[1], q2[0], q2[1])
for _ in range(500):
    add(Q, "goany_nearer_q", *[R.randrange(-100, 100) for _ in range(6)])
for n, d in pairs:
    add(Q, "goany_q2intfloat", n, d)
for _ in range(500):
    add(Q, "goany_q2intfloat", R.randrange(I32_MIN, I32_MAX), R.randrange(I32_MIN, I32_MAX))
tb = [(1, 1), (1, 1000), (1, 90000), (1001, 30000), (1, 48000), (1, 0), (0, 1), (-1, 25),
      (1, -25), (I32_MAX, 1), (1, I32_MAX), (I32_MIN, 1)]
for a in [0, 1, -1, 3600, 90000, -90000, 1 << 40, I64_MAX, I64_MIN, 9007199254740993]:
    for bq in tb:
        for cq in tb:
            add(Q, "goany_rescale_q", big(a), bq[0], bq[1], cq[0], cq[1])
            add(Q, "goany_rescale_q_rnd", big(a), bq[0], bq[1], cq[0], cq[1], R.choice(rnds))

# ---- hashes and CRC ------------------------------------------------------------------------
msgs = [b"", b"a", b"abc", b"message digest", b"abcdefghijklmnopqrstuvwxyz",
        b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789",
        b"1234567890" * 8, b"abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq",
        b"The quick brown fox jumps over the lazy dog", bytes(range(256)), b"\0" * 64, b"\xff" * 127]
msgs += [bytes(R.randrange(256) for _ in range(n)) for n in (1, 15, 16, 17, 31, 32, 33, 55, 56, 57,
                                                            63, 64, 65, 100, 119, 120, 128, 1000)]
msgs += [bytes(range(16)), bytes(range(32))]
# libavutil/tests/md5.c and murmur3.c hash 1000 bytes of i*i and a 1 MB-like pattern: a shorter one.
msgs.append(bytes((i * i) & 0xff for i in range(1000)))
chunks = [0, 1, 3, 7, 15, 16, 17, 63, 64, 65]
for m in msgs:
    for ch in chunks:
        add("md5-wrap-go", "oneshot_md5", bts(b"\xff" * 16), bts(m), ch)
        add("murmur3-wrap-go", "oneshot_murmur3", bts(b"\xff" * 16), 0, bts(m), ch)
        for bits in (160, 224, 256):
            add("sha-wrap-go", "oneshot_sha", bts(b"\xff" * 32), bits, bts(m), ch)
    for seed in (1, 0x725acc55daddca55, -1, 42, 1 << 63):
        add("murmur3-wrap-go", "oneshot_murmur3", bts(b"\xff" * 16), big(u64(seed)), bts(m), R.choice(chunks))
    add("md5-wrap-go", "oneshot_md5", bts(b"\xff" * 15), bts(m), 0)
    add("md5-wrap-go", "oneshot_md5", bts(b"\x00" * 20), bts(m), 0)
    add("murmur3-wrap-go", "oneshot_murmur3", bts(b"\xff" * 15), 0, bts(m), 0)
    for bits in (0, 128, 384, 512, 159, -160):
        add("sha-wrap-go", "oneshot_sha", bts(b"\xff" * 32), bits, bts(m), 0)
    add("sha-wrap-go", "oneshot_sha", bts(b"\xff" * 31), 160, bts(m), 0)
    add("sha-wrap-go", "oneshot_sha", bts(b"\xff" * 40), 224, bts(m), 0)
# The split that av_murmur3_update hashes differently: a 16-byte block completed by a later call.
for n in range(1, 40):
    m = bytes(range(n))
    for ch in range(1, 18):
        add("murmur3-wrap-go", "oneshot_murmur3", bts(b"\xff" * 16), 0, bts(m), ch)

for m in msgs + [bytes(R.randrange(256) for _ in range(n)) for n in (183, 184, 185, 192, 193, 4096)]:
    for adler in (1, 0, 0xffffffff, 0xfff0fff0, 0x12345678, 65520 | (65520 << 16)):
        add("adler32-wrap-go", "goany_adler32_update", u64(adler) & 0xffffffff, bts(m))
# libavutil/tests/adler32.c's checksum: 1 MB of i*i bytes, here 5557 of them, plus a run of 0xff.
add("adler32-wrap-go", "goany_adler32_update", 1, bts(bytes((i * i) & 0xff for i in range(5557))))
add("adler32-wrap-go", "goany_adler32_update", 1, bts(b"\xff" * 6000))

C = "crc-wrap-go"
for m in msgs:
    for cid in range(8):
        for crc in (0, 0xffffffff, 1, 0x12345678):
            add(C, "oneshot_crc", cid, u64(crc) & 0xffffffff, bts(m))
# Polynomials other than the eight predefined ones (oneshot_crc covers those), so the port's
# table of predefined CRCs holds no value the recording also holds.
customs = [(0, 8, 0x9B), (0, 8, 0x31), (0, 16, 0x8BB7), (0, 16, 0x3D65), (0, 24, 0x5D6DCB),
           (0, 32, 0x1EDC6F41), (1, 32, 0x82F63B78), (1, 16, 0x8408), (1, 8, 0xE0), (0, 12, 0x80F),
           (1, 24, 0xDF3261), (0, 7, 0x09), (0, 33, 1), (0, 8, 0x100), (0, 16, 0x10000),
           (1, 32, 0xFFFFFFFF), (2, 16, 0x1021), (-1, 16, 0x1021)]
for le, bits, poly in customs:
    for ts in (257, 1024, 256, 0):
        for m in msgs[:14] + msgs[-3:]:
            add(C, "oneshot_crc_custom", le, bits, poly, ts, R.choice([0, 0xffffffff, 7]), bts(m))

os.makedirs("inputs", exist_ok=True)
for module, cases in sorted(OUT.items()):
    with open(os.path.join("inputs", module + ".jsonl"), "w", encoding="utf-8") as f:
        for c in cases:
            f.write(json.dumps(c) + "\n")
    print("%-18s %6d" % (module, len(cases)))
