import sys

LIMIT = 80


def slugify(text, sep="-"):
    if not text:
        raise ValueError("text must not be empty")
    return sep.join(text.lower().split())


def _private():
    return 1


class Box:
    size = 3

    def __init__(self, items):
        self.items = items

    def first(self):
        if not self.items:
            raise IndexError("empty box")
        return self.items[0]


def main():
    if len(sys.argv) < 2:
        sys.exit(2)
    print(slugify(sys.argv[1]))
