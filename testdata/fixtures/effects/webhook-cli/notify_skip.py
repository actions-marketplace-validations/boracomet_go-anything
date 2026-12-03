"""The port that forgets the webhook: same output, no call."""
import sys

name = sys.argv[1] if len(sys.argv) > 1 else "nobody"
print("signed up", name)
