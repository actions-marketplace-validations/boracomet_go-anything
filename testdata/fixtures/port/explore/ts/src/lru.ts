export class Lru {
  private items: Map<string, number>
  private capacity: number
  constructor(capacity: number) {
    if (capacity < 0) throw new RangeError('capacity')
    this.capacity = capacity
    this.items = new Map()
  }
  get(key: string): number | undefined {
    const value = this.items.get(key)
    if (value === undefined) return undefined
    this.items.delete(key)
    this.items.set(key, value)
    return value
  }
  set(key: string, value: number): void {
    this.items.delete(key)
    this.items.set(key, value)
    if (this.items.size > this.capacity) {
      const oldest = this.items.keys().next().value as string
      this.items.delete(oldest)
    }
  }
  size(): number {
    return this.items.size
  }
}
