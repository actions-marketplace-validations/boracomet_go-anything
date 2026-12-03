import com.example.jdk.Jdk;
import com.example.jdk.JdkInts;

/**
 * A caller of the original, which check.sh compiles once against the original classes and once
 * against the Go port's wrapper classes, unchanged, and runs both: the output must be the same
 * bytes. go-anything's own code (MIT OR Apache-2.0).
 */
public final class Cli {
    private Cli() {}

    interface Call {
        Object run();
    }

    private static void show(String what, Call call) {
        String out;
        try {
            out = String.valueOf(call.run());
        } catch (RuntimeException e) {
            out = e.getClass().getName() + ": " + e.getMessage();
        }
        System.out.println(what + " -> " + out);
    }

    public static void main(String[] args) {
        String[] texts = {"hello world", "a+b=c&d", "café ü", "😀 & 日本", "", "~*-_."};
        for (String t : texts) {
            String enc = Jdk.formEncode(t);
            show("formEncode(" + t + ")", () -> enc);
            show("formDecode(" + enc + ")", () -> Jdk.formDecode(enc));
        }
        for (String t : new String[] {"%", "%zz", "%C3%28", "%E2%82", "+%20+"}) {
            show("formDecode(" + t + ")", () -> Jdk.formDecode(t));
        }
        int[] nums = {0, 1, -1, 42, 255, Integer.MAX_VALUE, Integer.MIN_VALUE, 0x12345678};
        for (int n : nums) {
            for (int r : new int[] {2, 10, 16, 36, 99}) {
                String s = JdkInts.toRadix(n, r);
                show("toRadix(" + n + ", " + r + ")", () -> s);
                show("parseInt(" + s + ", " + r + ")", () -> JdkInts.parseInt(s, r));
            }
            show("reverse(" + n + ")", () -> JdkInts.reverse(n));
            show("bitCount(" + n + ")", () -> JdkInts.bitCount(n));
            show("numberOfLeadingZeros(" + n + ")", () -> JdkInts.numberOfLeadingZeros(n));
            show("numberOfTrailingZeros(" + n + ")", () -> JdkInts.numberOfTrailingZeros(n));
            show("highestOneBit(" + n + ")", () -> JdkInts.highestOneBit(n));
            show("rotateLeft(" + n + ", 37)", () -> JdkInts.rotateLeft(n, 37));
            show("signum(" + n + ")", () -> JdkInts.signum(n));
            show("divideUnsigned(" + n + ", 7)", () -> JdkInts.divideUnsigned(n, 7));
            show("divideUnsigned(" + n + ", 0)", () -> JdkInts.divideUnsigned(n, 0));
        }
        for (String s : new String[] {"١٢٣", "-80000000", "+", "12a"}) {
            show("parseInt(" + s + ", 16)", () -> JdkInts.parseInt(s, 16));
        }
    }
}
