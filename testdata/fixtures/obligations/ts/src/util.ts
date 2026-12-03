export const LIMIT = 80
export enum Mode { Fast, Safe }
export function clamp(n: number, lo: number, hi: number): number {
  if (lo > hi) throw new Error('lo > hi')
  return Math.max(lo, Math.min(n, hi))
}
export const double = (x: number) => x * 2
export function home(): string {
  return process.env.KIT_HOME ?? process.env['KIT_FALLBACK'] ?? ''
}
export function lookup(name: string) {
  return process.env[name]
}
