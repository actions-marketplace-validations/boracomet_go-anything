"""Prime counting, the slow way: trial division."""


def count_primes(limit: int) -> int:
    """How many primes are below limit."""
    if limit < 0 or limit > 20000:
        raise ValueError("limit must be from 0 to 20000")
    found = 0
    for n in range(2, limit):
        d = 2
        prime = True
        while d * d <= n:
            if n % d == 0:
                prime = False
                break
            d += 1
        if prime:
            found += 1
    return found


def describe(limit: int) -> str:
    """A sentence about the primes below limit."""
    return f"{count_primes(limit)} primes below {limit}"
