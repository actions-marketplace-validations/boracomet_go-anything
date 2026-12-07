// Scores for the profile fixture: a tsc build of this file is run as `node dist/main.js`.
// dist/ and its maps are committed, so the tests need node and not tsc; rebuild with
// `npx tsc -p .` after editing a source here.

/** One value's weight. */
export const WEIGHT = 0.5;

/**
 * Adds up a score for every value, the way a hot loop would.
 */
export function scoreAll(values: number[]): number {
  let total = 0;
  for (const v of values) {
    for (let r = 0; r < 200; r++) {
      total += Math.sin(v * WEIGHT * r) * Math.cos(v + r) + Math.sqrt(Math.abs(v) + r);
    }
  }
  return total;
}
