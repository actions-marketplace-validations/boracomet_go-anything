"""Functions that change their arguments, print, keep key order or raise their own error class.

The first four are rust-anything's `tests/post_call_state.rs` Python source."""


class EmptyError(ValueError):
    """Raised by `first` on an empty list."""


def sort_in_place(xs: list[int]) -> None:
    xs.sort()


def bump(d: dict[str, int]) -> int:
    d['n'] = d.get('n', 0) + 1
    return d['n']


def shout(s: str) -> str:
    print(s)
    return s.upper()


def total(xs: list[int]) -> int:
    return sum(xs)


def tally(words: list[str]) -> dict[str, int]:
    """Occurrences of each word, in first-seen order."""
    counts: dict[str, int] = {}
    for w in words:
        counts[w] = counts.get(w, 0) + 1
    return counts


def first(xs: list[str]) -> str:
    if not xs:
        raise EmptyError("no items")
    return xs[0]
