// Prime counting, the slow way: trial division.

/** How many primes are below limit. */
export function countPrimes(limit: number): number {
  if (!Number.isInteger(limit) || limit < 0 || limit > 200000) {
    throw new RangeError('limit must be a whole number from 0 to 200000')
  }
  let found = 0
  for (let n = 2; n < limit; n++) {
    let prime = true
    for (let d = 2; d * d <= n; d++) {
      if (n % d === 0) {
        prime = false
        break
      }
    }
    if (prime) found++
  }
  return found
}

/** A sentence about the primes below limit. */
export function describe(limit: number): string {
  return `${countPrimes(limit)} primes below ${limit}`
}
