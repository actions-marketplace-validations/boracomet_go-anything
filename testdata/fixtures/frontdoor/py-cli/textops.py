"""Two small text functions: the unit the front door hands over to Go."""


def exclaim(text: str) -> str:
    return text + "!"


def reverse_words(text: str) -> str:
    return " ".join(reversed(text.split(" ")))
