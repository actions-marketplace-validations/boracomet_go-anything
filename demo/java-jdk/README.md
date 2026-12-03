# Java: JDK code

The JDK's own Java, from this machine's openjdk 27 (`lib/src.zip`), ported to Go and called from
Java through the Go library:

- `original/src/main/java/com/example/jdk/URLEncoder.java` and `URLDecoder.java` are
  `java.net.URLEncoder` and `java.net.URLDecoder`, moved to package `com.example.jdk`
  (`jdk.internal.util.ImmutableBitSetPredicate` replaced by `BitSet::get`, which is not exported
  outside java.base).
- `JdkInts.java` holds static methods of `java.lang.Integer`: `parseInt(String, int)`,
  `toString(int, int)` (as `toRadix`), `reverse`, `reverseBytes`, `bitCount`,
  `numberOfLeadingZeros`, `numberOfTrailingZeros`, `highestOneBit`, `rotateLeft`, `signum`,
  `divideUnsigned`, as the JDK writes them (see the note at the top of the file for the two
  changes).
- `Jdk.java` is the facade an application calls: URL form encoding and decoding in UTF-8.
  `URLEncoder.encode` and `URLDecoder.decode` themselves are overloaded and take a `Charset`, so
  `bridge` keeps them in Java.

These files are under the GNU General Public License version 2 with the Classpath Exception, as
their headers say; the headers are kept. `Jdk.java`, `Cli.java`, `inputs.jsonl`, `check.sh` and
the port are go-anything's (MIT OR Apache-2.0).

rust-anything proved Java on JDK 21 classes behind a facade (`demo/real-world/java-jdk-rs`); this
demo ports the JDK's source itself.

- `inputs.jsonl` are calls a caller makes, on top of what `record` generates (`record --inputs
  inputs.jsonl --messages`: error messages are compared too).
- `go/jdk-go/port/port.go` is the port, by hand: Java's 32-bit `int` as `int32`, shift counts
  modulo 32, `Character.digit` over any Unicode decimal digit, and Java's UTF-8 decoder, which
  replaces each malformed sequence with one U+FFFD.
- `check.sh` builds the port and runs `diff`, `gate`, and `Cli.java` (a caller, unchanged)
  compiled once against the original classes and once against the wrapper classes in
  `go/jdk-go/java/` (which call the Go library through the FFM API), and requires the same bytes
  from both. It needs a JDK 22 or newer.
