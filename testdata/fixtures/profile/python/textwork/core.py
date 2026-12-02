import time


def crunch(n: int) -> int:
    """One clearly hot function: a long loop, few calls."""
    total = 0
    for i in range(n):
        total = (total + i * i) % 1000003
    return total


def score(query: str, text: str) -> int:
    """A hot leaf: tiny work, called once per item."""
    hits = 0
    for ch in query:
        if ch in text:
            hits += 1
    return hits


def best_match(query: str, items: list[str]) -> int:
    best = 0
    for item in items:
        s = score(query, item)
        if s > best:
            best = s
    return best


def wait_for(seconds: float) -> float:
    """Only waits."""
    time.sleep(seconds)
    return seconds
