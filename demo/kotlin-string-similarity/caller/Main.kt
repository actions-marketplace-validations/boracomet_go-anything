// A caller of the facade, unchanged between the original and the Go port: check.sh compiles it
// once with the original files and once with the wrapper in place of Facade.kt. It reads
// `fn<TAB>first<TAB>second` lines and prints each answer.
import com.aallam.similarity.damerauLevenshtein
import com.aallam.similarity.jaroWinkler
import com.aallam.similarity.lcsDistance
import com.aallam.similarity.lcsLength
import com.aallam.similarity.levenshtein
import com.aallam.similarity.normalizedLevenshtein
import com.aallam.similarity.optimalStringAlignment

fun main() {
    val input = System.`in`.bufferedReader(Charsets.UTF_8)
    for (line in input.lineSequence()) {
        val parts = line.split('\t')
        if (parts.size != 3) continue
        val (fn, a, b) = parts
        val answer: Any = when (fn) {
            "levenshtein" -> levenshtein(a, b)
            "normalizedLevenshtein" -> normalizedLevenshtein(a, b)
            "damerauLevenshtein" -> damerauLevenshtein(a, b)
            "optimalStringAlignment" -> optimalStringAlignment(a, b)
            "lcsLength" -> lcsLength(a, b)
            "lcsDistance" -> lcsDistance(a, b)
            "jaroWinkler" -> jaroWinkler(a, b)
            else -> continue
        }
        println("$fn($a, $b) = $answer")
    }
    println("limit: " + levenshtein("kitten", "sitting", 2))
}
