// The workload: counts the primes below many limits, again and again.
import { countPrimes } from './primes.ts'

let total = 0
for (let round = 0; round < 2; round++) {
  for (let i = 0; i < 40; i++) total += countPrimes(150000 + 97 * i)
}
console.log(total)
