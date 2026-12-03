export * from './util'
export { slug as toSlug } from './slug'
export default class Kit {
  static create() { return new Kit() }
  run(x: number) { if (x < 0) { throw new RangeError('negative') } return x }
}
