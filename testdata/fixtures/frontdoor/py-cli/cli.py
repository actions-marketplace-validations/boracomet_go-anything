"""textops: exclaim and reverse come from the textops unit; stats stays in Python."""
import sys

import textops


def main(argv):
    if not argv:
        print("usage: textops <exclaim|reverse|stats> TEXT...", file=sys.stderr)
        return 2
    command, rest = argv[0], argv[1:]
    text = " ".join(rest)
    if command == "exclaim":
        print(textops.exclaim(text))
    elif command == "reverse":
        print(textops.reverse_words(text))
    elif command == "stats":
        print(f"{len(text)} characters, {len(rest)} words")
    else:
        print(f"unknown command: {command}", file=sys.stderr)
        return 2
    return 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
