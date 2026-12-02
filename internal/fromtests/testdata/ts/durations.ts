const SECONDS: Record<string, number> = { h: 3600, m: 60, s: 1 }

/** Seconds in a duration written as `1h30m`, `90s` or `2h`. */
export function parseDuration(text: string): number {
  const trimmed = text.trim()
  if (trimmed === '') throw new RangeError('empty duration')
  let total = 0
  let at = 0
  for (const m of trimmed.matchAll(/(\d+)([hms])/g)) {
    if (m.index !== at) throw new RangeError(`bad duration: ${text}`)
    total += Number(m[1]) * SECONDS[m[2]]
    at = m.index + m[0].length
  }
  if (at !== trimmed.length) throw new RangeError(`bad duration: ${text}`)
  return total
}

/** The duration back as text: `1h30m`, or `1:30:00` when short. */
export function formatDuration(seconds: number, short: boolean): string {
  if (seconds < 0) throw new RangeError('negative duration')
  const h = Math.floor(seconds / 3600)
  const m = Math.floor((seconds % 3600) / 60)
  const s = seconds % 60
  if (short) return `${h}:${String(m).padStart(2, '0')}:${String(s).padStart(2, '0')}`
  const parts = [[h, 'h'], [m, 'm'], [s, 's']].filter(([n]) => n).map(([n, u]) => `${n}${u}`)
  return parts.join('') || '0s'
}
