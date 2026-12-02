import { test } from 'node:test'
import assert from 'node:assert/strict'
import { formatDuration, parseDuration } from '../durations.ts'

test('parses each part', () => {
  assert.equal(parseDuration('1h30m'), 5400)
  assert.equal(parseDuration('90s'), 90)
  assert.equal(parseDuration(' 2h '), 7200)
  assert.equal(parseDuration('1h1m1s'), 3661)
})

test('refuses what is not a duration', () => {
  for (const text of ['', '1x', 'h1', '1h 30m']) assert.throws(() => parseDuration(text), RangeError)
})

test('formats', () => {
  assert.equal(formatDuration(5400, false), '1h30m')
  assert.equal(formatDuration(5400, true), '1:30:00')
  assert.equal(formatDuration(0, false), '0s')
})
