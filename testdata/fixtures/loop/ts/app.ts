// The workload: counts the primes below many limits, again and again.
import { countPrimes } from './primes.ts'

let total = 0
for (let round = 0; round < 8; round++) {
  for (let i = 0; i < 40; i++) total += countPrimes(15000 + 97 * i)
}
console.log(total)
