"""A small score per string: too little work per call to pay for a call into Go."""


def score(s: str) -> int:
    total = 0
    for ch in s:
        total += ord(ch) % 7
    return total
