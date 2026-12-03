// go-anything's demo: one top-level function per algorithm of string-similarity-kotlin, each only
// calling the library's class. A go-anything unit is a file of JVM static functions; the library's
// algorithms are instance methods, so this file is the unit `bridge` reads and the wrapper replaces.
@file:JvmName("StringSimilarity")

package com.aallam.similarity

fun levenshtein(first: String, second: String, limit: Int = Int.MAX_VALUE): Int =
    Levenshtein().distance(first, second, limit)

fun normalizedLevenshtein(first: String, second: String): Double =
    NormalizedLevenshtein().distance(first, second)

fun damerauLevenshtein(first: String, second: String): Int =
    DamerauLevenshtein().distance(first, second)

fun optimalStringAlignment(first: String, second: String): Int =
    OptimalStringAlignment().distance(first, second)

fun lcsLength(first: String, second: String): Int =
    LongestCommonSubsequence().length(first, second)

fun lcsDistance(first: String, second: String): Int =
    LongestCommonSubsequence().distance(first, second)

fun jaroWinkler(first: String, second: String): Double =
    JaroWinkler().similarity(first, second)
