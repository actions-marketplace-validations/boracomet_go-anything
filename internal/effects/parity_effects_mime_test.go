package effects

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
)

// Ports of the `#[cfg(test)]` tests of rust-anything's src/mime.rs and of tests/mime.rs: the
// mail view the SMTP sink records.

func pfxContains(t *testing.T, out string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(out, w) {
			t.Errorf("want %q in:\n%s", w, out)
		}
	}
}

func pfxSHA256(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// src/mime.rs

func TestParityAnAttachmentOfOneByteReadsOneByte(t *testing.T) {
	mail := "From: a@b.test\r\nTo: c@d.test\r\nSubject: one\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=b1\r\n\r\n--b1\r\n" +
		"Content-Type: application/octet-stream\r\n" +
		"Content-Disposition: attachment; filename=\"one.bin\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n\r\n/w==\r\n--b1--\r\n"
	out := FormatEmail(mail)
	pfxContains(t, out, "attachment one.bin (application/octet-stream, 1 byte, sha256:")
	if strings.Contains(out, "1 bytes") {
		t.Error(out)
	}
}

func TestParityAMultipartBodyWithoutItsClosingBoundaryKeepsItsLastPart(t *testing.T) {
	mail := "From: a@b.test\r\nSubject: cut\r\nMIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=b1\r\n\r\n" +
		"--b1\r\nContent-Type: text/plain\r\n\r\nfirst part\r\n" +
		"--b1\r\nContent-Type: text/plain\r\n\r\nlast part\r\n"
	pfxContains(t, FormatEmail(mail), "first part", "last part")
}

// The reference tests its own SHA-256; the Go side uses crypto/sha256, so the standard vectors
// are checked where the digest is printed: an attachment's line.
func TestParitySHA256MatchesStandardVectors(t *testing.T) {
	for body, want := range map[string]string{
		"":     "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855",
		"YWJj": "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
	} {
		mail := "Content-Type: application/octet-stream\r\nContent-Transfer-Encoding: base64\r\n\r\n" + body + "\r\n"
		pfxContains(t, FormatEmail(mail), "sha256:"+want+")")
	}
}

func TestParityLettreAndPythonMIMEProduceIdenticalOutput(t *testing.T) {
	python := "MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=\"===py_bound===\"\r\n" +
		"To: Alice <alice@example.test>\r\n" +
		"From: =?utf-8?q?Caf=C3=A9?= <app@example.test>\r\n" +
		"Subject: =?utf-8?q?Welcome_=E2=80=94?=\r\n" +
		" =?utf-8?b?IEFs?= =?utf-8?b?aWNl?=\r\n" +
		"Date: Mon, 24 Nov 2026 12:00:00 +0000\r\n" +
		"\r\n" +
		"--===py_bound===\r\n" +
		"Content-Type: multipart/alternative; boundary=\"===alt_py===\"\r\n" +
		"\r\n" +
		"--===alt_py===\r\n" +
		"Content-Type: text/plain; charset=\"utf-8\"\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"\r\n" +
		"Hello Alice =\r\n" +
		"from Caf=C3=A9!\r\n" +
		"--===alt_py===\r\n" +
		"Content-Type: text/html; charset=\"utf-8\"\r\n" +
		"Content-Transfer-Encoding: 7bit\r\n" +
		"\r\n" +
		"<p>Hello Alice</p>\r\n" +
		"--===alt_py===--\r\n" +
		"--===py_bound===\r\n" +
		"Content-Type: application/pdf\r\n" +
		"Content-Disposition: attachment; filename*=UTF-8''invoice%201.pdf\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"\r\n" +
		"JVBERi0xLjQ=\r\n" +
		"--===py_bound===--\r\n"
	lettre := "From: =?UTF-8?B?Q2Fmw6k=?= <app@example.test>\r\n" +
		"To: Alice <alice@example.test>\r\n" +
		"Subject: Welcome — Alice\r\n" +
		"Message-ID: <abc123@rust.local>\r\n" +
		"MIME-Version: 1.0\r\n" +
		"Content-Type: multipart/mixed; boundary=lettre_outer_99\r\n" +
		"\r\n" +
		"--lettre_outer_99\r\n" +
		"Content-Type: multipart/alternative; boundary=lettre_inner_42\r\n" +
		"\r\n" +
		"--lettre_inner_42\r\n" +
		"Content-Type: text/plain; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"\r\n" +
		"SGVsbG8gQWxpY2UgZnJvbSBDYWbDqSE=\r\n" +
		"--lettre_inner_42\r\n" +
		"Content-Type: text/html; charset=utf-8\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n" +
		"\r\n" +
		"<p>Hello Alice</p>\r\n" +
		"--lettre_inner_42--\r\n" +
		"--lettre_outer_99\r\n" +
		"Content-Type: application/pdf; name=\"invoice 1.pdf\"\r\n" +
		"Content-Transfer-Encoding: base64\r\n" +
		"Content-Disposition: attachment; filename=\"invoice 1.pdf\"\r\n" +
		"\r\n" +
		"JVBERi0xLjQ=\r\n" +
		"--lettre_outer_99--\r\n"
	py, rs := FormatEmail(python), FormatEmail(lettre)
	if py != rs {
		t.Fatalf("python:\n%s\nlettre:\n%s", py, rs)
	}
	want := fmt.Sprintf("From: Café <app@example.test>\n"+
		"To: Alice <alice@example.test>\n"+
		"Subject: Welcome — Alice\n"+
		"part text/plain\n"+
		"Hello Alice from Café!\n"+
		"part text/html\n"+
		"<p>Hello Alice</p>\n"+
		"attachment invoice 1.pdf (application/pdf, 8 bytes, sha256:%s)\n", pfxSHA256([]byte("%PDF-1.4")))
	if py != want {
		t.Fatalf("got:\n%s\nwant:\n%s", py, want)
	}
}

func TestParityRFC2047SplitMultibyteAndLatin1Decode(t *testing.T) {
	if got := decodeHeaderValue("=?utf-8?q?=C3?= =?utf-8?q?=A9?="); got != "é" {
		t.Errorf("%q", got)
	}
	if got := decodeHeaderValue("=?ISO-8859-1?Q?Caf=E9?= bar"); got != "Café bar" {
		t.Errorf("%q", got)
	}
}

func TestParityISO2022JPEncodedWordsKeepTheirBoundaries(t *testing.T) {
	if got := decodeHeaderValue("=?iso-2022-jp?Q?=1B$B$\"=1B(B?= =?iso-2022-jp?Q?=1B$B$\"=1B(B?="); got != "ああ" {
		t.Errorf("%q", got)
	}
	if got := decodeHeaderValue("=?utf-8?q?=C3?= =?utf-8?q?=A9?="); got != "é" {
		t.Errorf("%q", got)
	}
}

func TestParityWindows1252DecodesItsPrintablePunctuation(t *testing.T) {
	if got := decodeHeaderValue("=?windows-1252?Q?=80_=93hi=94?="); got != "€ “hi”" {
		t.Errorf("%q", got)
	}
	mail := "Content-Type: text/plain; charset=\"windows-1252\"\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n\r\n=93hi=94 costs =805\r\n"
	pfxContains(t, FormatEmail(mail), "part text/plain\n“hi” costs €5\n")
	for _, c := range []struct {
		b       []byte
		charset string
		want    string
	}{
		{[]byte{0x80, 0x81, 0x93}, "cp1252", "€\u0081“"},
		{[]byte{0x80, 0x93, 0x94}, "iso-8859-1", "\u0080\u0093\u0094"},
		{[]byte{0xe9}, "latin1", "é"},
	} {
		if got := decodeCharset(c.b, c.charset); got != c.want {
			t.Errorf("%s % x: %q, want %q", c.charset, c.b, got, c.want)
		}
	}
}

func TestParityOtherCharsetsDecodeAndKeepUnknownBytesReadable(t *testing.T) {
	for _, c := range []struct {
		b       []byte
		charset string
		want    string
	}{
		{[]byte{0xa1}, "iso-8859-2", "Ą"},
		{[]byte{0xd0, 0xd2, 0xc9, 0xd7, 0xc5, 0xd4}, "koi8-r", "привет"},
		{[]byte{0x82, 0xb1, 0x82, 0xf1, 0x82, 0xc9, 0x82, 0xbf, 0x82, 0xcd}, "shift_jis", "こんにちは"},
		{[]byte("hi"), "x-no-such-charset", "[x-no-such-charset bytes: 6869]"},
		{[]byte{0x82}, "shift_jis", "[shift_jis bytes: 82]"},
	} {
		if got := decodeCharset(c.b, c.charset); got != c.want {
			t.Errorf("%s % x: %q, want %q", c.charset, c.b, got, c.want)
		}
	}
}

func TestParityGenericUTF16ReadsTheBOM(t *testing.T) {
	for _, c := range []struct {
		b    []byte
		want string
	}{
		{[]byte{0xfe, 0xff, 0x00, 0x41}, "A"},
		{[]byte{0xff, 0xfe, 0x41, 0x00}, "A"},
		{[]byte{0xfe}, "[utf-16 bytes: fe]"},
		{[]byte{0xef, 0xbb, 0xbf, 0x41, 0x42}, "[utf-16 bytes: efbbbf4142]"},
	} {
		if got := decodeCharset(c.b, "utf-16"); got != c.want {
			t.Errorf("% x: %q, want %q", c.b, got, c.want)
		}
	}
}

// tests/mime.rs

func TestParityWindows1252HeaderAndQuotedPrintableBodyDecode(t *testing.T) {
	mail := "Subject: =?windows-1252?Q?=80_=93hi=94?=\r\n" +
		"Content-Type: text/plain; charset=\"windows-1252\"\r\n" +
		"Content-Transfer-Encoding: quoted-printable\r\n\r\n=93hi=94 costs =805\r\n"
	out := FormatEmail(mail)
	pfxContains(t, out, "Subject: € “hi”\n", "part text/plain\n“hi” costs €5\n")
	if strings.ContainsAny(out, "\u0080\u0093") {
		t.Error(out)
	}
}

func TestParityLatin1HeaderDecodesByteForByte(t *testing.T) {
	pfxContains(t, FormatEmail("Subject: =?ISO-8859-1?Q?Caf=E9?=\r\n\r\n"), "Subject: Café\n")
}

func TestParityISO2022JPEncodedWordsStaySeparateInAHeader(t *testing.T) {
	pfxContains(t, FormatEmail("Subject: =?iso-2022-jp?Q?=1B$B$\"=1B(B?= =?iso-2022-jp?Q?=1B$B$\"=1B(B?=\r\n\r\n"), "Subject: ああ\n")
}

func TestParityUTF16BodyReadsTheBOM(t *testing.T) {
	mail := "Content-Type: text/plain; charset=\"utf-16\"\r\nContent-Transfer-Encoding: base64\r\n\r\n/v8AQQ==\r\n"
	pfxContains(t, FormatEmail(mail), "part text/plain\nA\n")
}

func TestParityHeadersWithMultibyteTextAroundEncodedWordsDecode(t *testing.T) {
	for subject, want := range map[string]string{
		"é":                 "é",
		"=?UTF-8?Q?a?=é":    "aé",
		"=?UTF-8?Q?hello?=": "hello",
		"é =?UTF-8?Q?a?=":   "é a",
	} {
		pfxContains(t, FormatEmail("Subject: "+subject+"\r\n\r\n"), "Subject: "+want+"\n")
	}
}

// pfxEncoded is a message with the subject and the body in charset, as an encoded word and base64.
func pfxEncoded(charset, subjectB64, bodyB64 string) string {
	return fmt.Sprintf("Subject: =?%s?B?%s?=\r\nContent-Type: text/plain; charset=\"%s\"\r\n"+
		"Content-Transfer-Encoding: base64\r\n\r\n%s\r\n", charset, subjectB64, charset, bodyB64)
}

func TestParityCommonCharsetsDecodeInHeadersAndBodies(t *testing.T) {
	pfxContains(t, FormatEmail("Subject: =?iso-8859-2?B?WmG/87Pm?=\r\n\r\n"), "Subject: Zażółć\n")
	pfxContains(t, FormatEmail("Content-Type: text/plain; charset=\"koi8-r\"\r\n"+
		"Content-Transfer-Encoding: quoted-printable\r\n\r\n=D0=D2=C9=D7=C5=D4\r\n"), "part text/plain\nпривет\n")
	pfxContains(t, FormatEmail("Content-Type: text/plain; charset=\"shift_jis\"\r\n"+
		"Content-Transfer-Encoding: base64\r\n\r\ngrGC8YLJgr+CzQ==\r\n"), "part text/plain\nこんにちは\n")
	pfxContains(t, FormatEmail(pfxEncoded("windows-1251", "z/Do4uXy", "z/Do4uXy")), "Subject: Привет\n", "part text/plain\nПривет\n")
}

func TestParityWindows1251TextsDecodeAndStayDistinct(t *testing.T) {
	privet := FormatEmail(pfxEncoded("windows-1251", "z/Do4uXy", "z/Do4uXy"))
	proschai := FormatEmail(pfxEncoded("windows-1251", "z/Du+eDp", "z/Du+eDp"))
	pfxContains(t, privet, "Subject: Привет\n", "part text/plain\nПривет\n")
	pfxContains(t, proschai, "Subject: Прощай\n")
	if privet == proschai {
		t.Errorf("same:\n%s", privet)
	}
}

func TestParityTwoDifferentTextsInAnUnknownCharsetDoNotReadAsTheSame(t *testing.T) {
	privet := pfxEncoded("x-no-such-charset", "z/Do4uXy", "z/Do4uXy")
	proschai := pfxEncoded("x-no-such-charset", "z/Du+eDp", "z/Du+eDp")
	a, b := FormatEmail(privet), FormatEmail(proschai)
	if a == b {
		t.Errorf("same:\n%s", a)
	}
	pfxContains(t, a, "x-no-such-charset bytes:")
	if strings.ContainsRune(a, '�') || a != FormatEmail(privet) {
		t.Error(a)
	}
}

func TestParityBytesThatAreNotUTF8AreKeptNotReplaced(t *testing.T) {
	a := FormatEmail("Subject: x\r\nContent-Transfer-Encoding: base64\r\n\r\n/wA=\r\n")
	b := FormatEmail("Subject: x\r\nContent-Transfer-Encoding: base64\r\n\r\n/gA=\r\n")
	if a == b {
		t.Errorf("same:\n%s", a)
	}
	pfxContains(t, a, "utf-8 bytes: ff00")
}

func TestParityTheHeadersAReplyOrAReaderGoesByArePartOfTheMessage(t *testing.T) {
	plain := FormatEmail("From: a@x.test\r\nSubject: s\r\n\r\nbody\r\n")
	with := FormatEmail("From: a@x.test\r\nSubject: s\r\nReply-To: attacker@evil.test\r\nX-Priority: 1\r\n" +
		"In-Reply-To: <1@x.test>\r\nList-Unsubscribe: <mailto:u@x.test>\r\n\r\nbody\r\n")
	if plain == with {
		t.Error(with)
	}
	pfxContains(t, with, "Reply-To: attacker@evil.test\n", "X-Priority: 1\n", "In-Reply-To: <1@x.test>\n", "List-Unsubscribe: <mailto:u@x.test>\n")
	dated := FormatEmail("From: a@x.test\r\nSubject: s\r\nDate: Mon, 1 Jan 2024 00:00:00 +0000\r\nMessage-ID: <9@x>\r\nX-Mailer: m\r\n\r\nbody\r\n")
	if plain != dated {
		t.Errorf("%q != %q", plain, dated)
	}
}
