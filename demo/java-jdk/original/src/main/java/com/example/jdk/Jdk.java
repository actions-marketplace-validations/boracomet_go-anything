package com.example.jdk;

import java.nio.charset.StandardCharsets;

/**
 * The demo's facade over the JDK code beside it: URLEncoder and URLDecoder take a Charset, which
 * does not cross the bridge, and both are overloaded, which keeps every overload in Java. These
 * are the UTF-8 calls an application makes. go-anything's own code (MIT OR Apache-2.0).
 */
public final class Jdk {
    private Jdk() {}

    /** URLEncoder.encode(text, UTF_8). */
    public static String formEncode(String text) {
        return URLEncoder.encode(text, StandardCharsets.UTF_8);
    }

    /** URLDecoder.decode(text, UTF_8). */
    public static String formDecode(String text) {
        return URLDecoder.decode(text, StandardCharsets.UTF_8);
    }
}
