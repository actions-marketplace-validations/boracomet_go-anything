package com.example.text;

/** A checked exception: callers of hexByte must catch it. */
public final class BadInputException extends Exception {
    public BadInputException(String message) {
        super(message);
    }
}
