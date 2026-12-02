"""Matching helpers a search box calls once per key: the leaves `bridge --batch` is for."""


def score(text: str, query: str) -> float:
    """How well `query` matches `text`: 0.0 when a character of the query is missing, else its
    characters found in order, one that follows the previous match counting double, over twice
    the query's length."""
    if not query:
        return 1.0
    total = 0.0
    at = 0
    last = -2
    for c in query:
        i = text.find(c, at)
        if i < 0:
            return 0.0
        total += 2.0 if i == last + 1 else 1.0
        last = i
        at = i + 1
    return total / (2 * len(query))


def slug(text: str, sep: str) -> str:
    """The ASCII letters and digits of `text`, lower-cased, words joined by `sep`."""
    cleaned = "".join(c.lower() if c.isascii() and c.isalnum() else " " for c in text)
    return sep.join(cleaned.split())


def long_enough(text: str, n: int) -> bool:
    return len(text) >= n


def pages(total: int, per_page: int) -> int:
    """Pages needed for `total` items, `per_page` to a page."""
    if per_page <= 0:
        raise ValueError("per_page must be positive")
    return -(-total // per_page)


def echo(value):
    """Gives back what it was given: values of every shape cross the bridge and come back."""
    return value


def pair(a: str, r: str) -> str:
    """Parameters named like the wrapper's own locals once were."""
    return a + "/" + r
