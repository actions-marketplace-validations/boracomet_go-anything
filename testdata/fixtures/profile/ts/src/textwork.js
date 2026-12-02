import { execSync } from "node:child_process";

/**
 * One clearly hot function: a long loop, few calls.
 * @param {number} n
 * @returns {number}
 */
export function crunch(n) {
  let total = 0;
  for (let i = 0; i < n; i++) total = (total + i * i) % 1000003;
  return total;
}

/**
 * A hot leaf: tiny work, called once per item.
 * @param {string} query
 * @param {string} text
 * @returns {number}
 */
export function score(query, text) {
  let hits = 0;
  for (const ch of query) if (text.includes(ch)) hits++;
  return hits;
}

/**
 * @param {string} query
 * @param {string[]} items
 * @returns {number}
 */
export function bestMatch(query, items) {
  let best = 0;
  for (const item of items) {
    const s = score(query, item);
    if (s > best) best = s;
  }
  return best;
}

/**
 * Only waits, in a child process.
 * @param {number} seconds
 * @returns {number}
 */
export function waitFor(seconds) {
  execSync(`sleep ${seconds}`);
  return seconds;
}
