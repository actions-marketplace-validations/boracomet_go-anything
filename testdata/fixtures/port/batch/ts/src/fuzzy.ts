// Matching helpers a search box calls once per key: the leaves `bridge --batch` is for.

export function score(text: string, query: string): number {
  const t = [...text];
  const q = [...query];
  if (q.length === 0) return 1;
  let total = 0;
  let at = 0;
  let last = -2;
  for (const c of q) {
    const i = t.indexOf(c, at);
    if (i < 0) return 0;
    total += i === last + 1 ? 2 : 1;
    last = i;
    at = i + 1;
  }
  return total / (2 * q.length);
}

export function slug(text: string, sep: string): string {
  return text
    .replace(/[^A-Za-z0-9]+/g, " ")
    .trim()
    .split(" ")
    .filter(Boolean)
    .map((w) => w.toLowerCase())
    .join(sep);
}

export function longEnough(text: string, n: number): boolean {
  return [...text].length >= n;
}

export function pages(total: number, perPage: number): number {
  if (!(perPage > 0)) throw new RangeError("perPage must be positive");
  return Math.ceil(total / perPage);
}

// Gives back what it was given: values of every shape cross the bridge and come back.
export function echo(value: unknown): unknown {
  return value;
}

// Parameters named like the wrapper's own globals.
export function pair(at: string, busy: string): string {
  return at + "/" + busy;
}
