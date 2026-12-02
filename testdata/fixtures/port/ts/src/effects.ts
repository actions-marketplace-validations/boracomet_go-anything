// Functions that change their arguments, print, keep key order or throw.
// The first four are rust-anything's `tests/post_call_state.rs` TS source (`shout` is `loud` here,
// since text.ts has a `shout` of its own).
export function sortInPlace(xs: number[]): void { xs.sort((a, b) => a - b) }
export function bump(o: { n: number }): number { o.n += 1; return o.n }
export function loud(s: string): string { console.log(s); return s.toUpperCase() }
export function total(xs: number[]): number { let t = 0; for (const x of xs) t += x; return t }

export function tally(words: string[]): Record<string, number> {
  const out: Record<string, number> = {}
  for (const w of words) out[w] = (out[w] ?? 0) + 1
  return out
}

export function divide(a: number, b: number): number {
  if (b === 0) throw new RangeError('division by zero')
  return a / b
}

export class EmptyError extends Error {
  constructor (message: string) {
    super(message)
    this.name = 'EmptyError'
  }
}

export function first(xs: string[]): string {
  if (xs.length === 0) throw new EmptyError('no items')
  return xs[0]
}
