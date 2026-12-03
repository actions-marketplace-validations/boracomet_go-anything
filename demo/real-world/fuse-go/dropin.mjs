// The drop-in check: the Go batch (RelevanceBatch.rank over the list kept in Go) must rank a string
// list exactly as Fuse.js's own build does, `new Fuse(list, options).search(q)`, for 12 option sets
// and 15 queries over 435 strings (Fuse's books fixture, edge strings, and mixes of the two).
// Usage: node dropin.mjs <Fuse.js dist/fuse.mjs> <test/fixtures/books.json> <relevance-go/index.cjs>
import { readFileSync } from 'node:fs'
import { createRequire } from 'node:module'
const [fusePath, booksPath, wrapperPath] = process.argv.slice(2)
const Fuse = (await import(fusePath)).default
const { RelevanceBatch } = createRequire(import.meta.url)(wrapperPath)
const books = JSON.parse(readFileSync(booksPath, 'utf8'))
const titles = books.map(b => b.title)
const extra = ['Ćevapčići in Łódź', 'Straße und Weg', 'ΟΔΥΣΣΕΥΣ', 'emoji 😀 title', '   ', '', 'İstanbul nights',
  'a\tb\nc', 'naïve café crème brûlée', 'x'.repeat(80), 'The the the', 'old man and the sea']
const list = [...titles, ...extra]
for (let i = 0; i < 400; i++) list.push(titles[i % titles.length] + ' ' + extra[i % extra.length] + ' ' + i)
const queries = ['the', 'old', 'man war', 'wooster', 'jeeves', 'Th', 'cafe', 'lodz', 'strasse', 'odysseus',
  'istanbul', '😀', 'xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx', 'code of the wooster thank you jeeves syrup', 'qz']
const optionSets = [{}, { threshold: 0.3 }, { threshold: 1 }, { ignoreLocation: true }, { location: 10, distance: 5 },
  { isCaseSensitive: true }, { ignoreDiacritics: true }, { findAllMatches: true, minMatchCharLength: 2 },
  { ignoreFieldNorm: true }, { fieldNormWeight: 2 }, { distance: 0 }, { minMatchCharLength: 3, threshold: 0.5 }]
const batch = new RelevanceBatch(list)
let searches = 0, same = 0
const bad = []
for (const options of optionSets) {
  const fuse = new Fuse(list, options)
  for (const q of queries) {
    searches++
    const want = fuse.search(q).map(r => r.refIndex)
    const got = Array.from(batch.rank(q, options, -Number.MAX_VALUE))
    if (JSON.stringify(want) === JSON.stringify(got)) same++
    else bad.push({ q, options, want: want.slice(0, 5), got: got.slice(0, 5) })
  }
}
console.log(`${same}/${searches} searches over ${list.length} strings rank as new Fuse(list).search(q)`)
for (const b of bad.slice(0, 5)) console.log(JSON.stringify(b))
process.exit(same === searches ? 0 : 1)
