"""The workload: counts the primes below a few thousand limits."""
from primes import count_primes

total = 0
for i in range(60):
    total += count_primes(4000 + 97 * i)
print(total)
