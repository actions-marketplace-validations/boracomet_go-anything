package com.example.text;

import java.util.Arrays;
import java.util.List;
import java.util.Locale;

/** Methods that do more than return: go-anything's own, beside rust-anything's fixture. */
public final class Effects {
    private Effects() {}

    /** Appends "!" to each word in place and returns how many there are. */
    public static int exclaimAll(List<String> words) {
        for (int i = 0; i < words.size(); i++) {
            words.set(i, words.get(i) + "!");
        }
        return words.size();
    }

    /** Sorts xs in place and returns its sum (which wraps, as Java's long does). */
    public static long sortAndSum(long[] xs) {
        Arrays.sort(xs);
        long sum = 0;
        for (long x : xs) {
            sum += x;
        }
        return sum;
    }

    /** Prints text in upper case and returns its length in UTF-16 units. */
    public static int shout(String text) {
        String up = text.toUpperCase(Locale.ROOT);
        System.out.println(up);
        return up.length();
    }

    /** A hexadecimal byte, "00" to "ff": a checked exception for anything else. */
    public static int hexByte(String text) throws BadInputException {
        if (text.length() != 2) {
            throw new BadInputException("want two hex digits");
        }
        int hi = Character.digit(text.charAt(0), 16);
        int lo = Character.digit(text.charAt(1), 16);
        if (hi < 0 || lo < 0) {
            throw new BadInputException("not hex: " + text);
        }
        return hi * 16 + lo;
    }

    /** The current time: stays in Java. */
    public static long now() {
        return System.currentTimeMillis();
    }
}
