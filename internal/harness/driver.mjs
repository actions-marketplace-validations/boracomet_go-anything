// go-anything's Node driver: runs calls on the original (TS/JS source) or on the Go port
// (through its index.cjs) and writes what each did, one JSON line per call, to file descriptor 3.
//
//   node driver.mjs <inputs.json> original
//   node driver.mjs <inputs.json> port <index.cjs>
//   node driver.mjs <inputs.json> bench <index.cjs> <min_ms>
//   node driver.mjs <inputs.json> baseline <index.cjs> <min_ms>   (the original alone)
//   node driver.mjs <inputs.json> sweep <index.cjs> <min_ms>      (batch sizes: see sweep below)
//
// inputs.json is {"cases": [{"fn", "module", "args"} or {"class", "module", "ctor", "calls"}]}.
// Before a call it writes {"start": i}; after it {"i": i, "ok" | "error" + "error_type",
// "args_after", "stdout", "now"}, or for a class scenario {"i": i, "results": [one {"ok"} or
// {"error", "error_type"} per step, the constructor first], "state" when "snapshot" asked for
// it}. Values use the
// record codec (go-anything's docs/wire.md). Written by go-anything; it is rust-anything's
// RECORD_JS and DIFF_JS with the comparison moved to Go.
import { createHash } from 'node:crypto'
import { existsSync, readFileSync, statSync, writeSync } from 'node:fs'
import * as nodeModule from 'node:module'
import { fileURLToPath, pathToFileURL } from 'node:url'

// Imports resolve as the app's build does (rust-anything's RESOLVE_JS): tsconfig `paths` aliases
// (exact keys first, then wildcards by longest prefix) and workspace packages by name to their
// source, then bundler-style relative imports: `./errors` for `./errors.ts`, and an emitted
// extension for the source one (`./util.js` for util.ts, `.mjs` for .mts, `.cjs` for .cts).
if (typeof nodeModule.registerHooks === 'function') {
  const aliasPriority = pattern => pattern.includes('*') ? pattern.indexOf('*') : Number.POSITIVE_INFINITY
  const aliases = JSON.parse(process.env.GO_ANYTHING_PATHS || '[]')
    .sort(([a], [b]) => aliasPriority(b) - aliasPriority(a))
  const workspace = JSON.parse(process.env.GO_ANYTHING_WORKSPACE || '{}')
  // --resolve-from: npm packages the original's tree has not installed come from this folder.
  const extra = process.env.GO_ANYTHING_RESOLVE_FROM
  const workspaceTargets = (specifier) => {
    for (const [name, src] of Object.entries(workspace)) {
      if (specifier === name) return [`${src}/index`]
      if (specifier.startsWith(`${name}/`)) return [`${src}/${specifier.slice(name.length + 1)}`, `${src}/${specifier.slice(name.length + 1)}/index`]
    }
    return []
  }
  const aliasTargets = (specifier) => {
    for (const [pattern, targets] of aliases) {
      const [prefix, suffix = ''] = pattern.split('*')
      const exact = !pattern.includes('*')
      if (exact ? specifier === pattern : specifier.startsWith(prefix) && specifier.endsWith(suffix) && specifier.length >= prefix.length + suffix.length) {
        const star = exact ? '' : specifier.slice(prefix.length, specifier.length - suffix.length)
        return targets.map(t => t.replace('*', () => star))
      }
    }
    return []
  }
  const suffixes = ['.ts', '.tsx', '.mts', '.js', '.mjs', '/index.ts', '/index.mts', '/index.js']
  const sourceCandidates = path => {
    const exact = path.match(/\.(mjs|cjs|jsx)$/)
    if (exact) {
      const replacement = { mjs: 'mts', cjs: 'cts', jsx: 'tsx' }[exact[1]]
      return [path, path.slice(0, -exact[1].length) + replacement]
    }
    const stem = path.replace(/\.js$/, '')
    return [stem, ...suffixes.map(suffix => stem + suffix)]
  }
  const isFile = p => existsSync(p) && statSync(p).isFile()
  nodeModule.registerHooks({
    resolve (specifier, context, next) {
      for (const target of [...aliasTargets(specifier), ...workspaceTargets(specifier)]) {
        for (const candidate of sourceCandidates(target)) {
          if (isFile(candidate)) return next(pathToFileURL(candidate).href, context)
        }
      }
      try {
        return next(specifier, context)
      } catch (error) {
        const missing = error?.code === 'ERR_MODULE_NOT_FOUND' || error?.code === 'ERR_UNSUPPORTED_DIR_IMPORT'
        if (!missing || !context.parentURL) throw error
        if (specifier.startsWith('.') || specifier.startsWith('/')) {
          const path = fileURLToPath(new URL(specifier, context.parentURL))
          for (const candidate of sourceCandidates(path)) {
            if (isFile(candidate)) return next(pathToFileURL(candidate).href, context)
          }
        } else if (extra) {
          return next(specifier, { ...context, parentURL: pathToFileURL(`${extra}/`).href })
        }
        throw error
      }
    },
  })
}

const MARKERS = ['$undefined', '$num', '$bigint', '$utf16', '$map', '$set', '$date', '$bytes', '$buffer', '$typed', '$object']
const looksLikeMarker = (v) => {
  const keys = Object.keys(v)
  return keys.length === 1 && MARKERS.includes(keys[0])
}
const enc = (v, stack = []) => {
  if (v === undefined) return { $undefined: true }
  if (typeof v === 'number') {
    if (Number.isNaN(v)) return { $num: 'NaN' }
    if (!Number.isFinite(v)) return { $num: v > 0 ? 'Infinity' : '-Infinity' }
    if (Object.is(v, -0)) return { $num: '-0' }
    return v
  }
  if (typeof v === 'string' && !v.isWellFormed()) return { $utf16: Array.from({ length: v.length }, (_, i) => v.charCodeAt(i)) }
  if (typeof v === 'bigint') return { $bigint: String(v) }
  if (typeof v === 'function') return { $function: v.name }
  if (typeof v === 'symbol') return { $symbol: String(v.description) }
  if (v === null || typeof v !== 'object') return v
  if (stack.includes(v)) return { $cycle: true }
  const next = [...stack, v]
  if (Array.isArray(v)) return v.map(x => enc(x, next))
  if (typeof Buffer !== 'undefined' && Buffer.isBuffer(v)) return { $buffer: [...v] }
  if (v instanceof Uint8Array) return { $bytes: [...v] }
  if (ArrayBuffer.isView(v) && !(v instanceof DataView)) return { $typed: { kind: v.constructor.name, values: [...v].map(x => enc(x, next)) } }
  if (v instanceof Map) return { $map: [...v].map(([k, x]) => [enc(k, next), enc(x, next)]) }
  if (v instanceof Set) return { $set: [...v].map(x => enc(x, next)) }
  if (v instanceof Date) return { $date: Number.isNaN(v.getTime()) ? 'Invalid' : v.toISOString() }
  if (v instanceof RegExp) return { $regexp: String(v) }
  if (v instanceof Error) return { $error: v.message }
  const plain = Object.fromEntries(Object.keys(v).map(k => [k, enc(v[k], next)]))
  // A function's mark is only ever written, never read by dec: data of that shape is wrapped.
  const functionShaped = '$function' in plain && Object.keys(plain).length === 1
  return looksLikeMarker(plain) || functionShaped ? { $object: plain } : plain
}
const dec = (v) => {
  if (Array.isArray(v)) return v.map(dec)
  if (v === null || typeof v !== 'object') return v
  if (!looksLikeMarker(v)) return Object.fromEntries(Object.entries(v).map(([k, x]) => [k, dec(x)]))
  if ('$object' in v) return Object.fromEntries(Object.entries(v.$object).map(([k, x]) => [k, dec(x)]))
  if ('$undefined' in v) return undefined
  if ('$num' in v) return Number(v.$num)
  if ('$bigint' in v) return BigInt(v.$bigint)
  if ('$utf16' in v) {
    let text = ''
    for (let i = 0; i < v.$utf16.length; i += 8192) text += String.fromCharCode(...v.$utf16.slice(i, i + 8192))
    return text
  }
  if ('$map' in v) return new Map(v.$map.map(([k, x]) => [dec(k), dec(x)]))
  if ('$set' in v) return new Set(v.$set.map(dec))
  if ('$date' in v) return new Date(v.$date)
  if ('$bytes' in v) return Uint8Array.from(v.$bytes)
  if ('$typed' in v) return globalThis[v.$typed.kind].from(v.$typed.values.map(dec))
  return Buffer.from(v.$buffer)
}

// The class of a thrown error: its constructor's name, else its `name`; a throw of anything
// but an Error counts as Error.
const errorType = (e) => {
  if (!(e instanceof Error)) return 'Error'
  const name = e.constructor?.name
  return name && name !== 'Error' ? name : (typeof e.name === 'string' && e.name ? e.name : 'Error')
}

const captureStdout = () => {
  const stream = process.stdout
  const original = stream.write
  let text = ''
  stream.write = function (chunk, encoding, callback) {
    text += typeof chunk === 'string' ? chunk : Buffer.from(chunk).toString(typeof encoding === 'string' ? encoding : 'utf8')
    const done = typeof encoding === 'function' ? encoding : callback
    if (typeof done === 'function') done()
    return true
  }
  return () => { stream.write = original; return text }
}
const encodeArgs = (args) => args.map(a => enc(a))

// go-anything: pinned clock goes here

const emit = line => writeSync(3, JSON.stringify(line) + '\n')

const [inputsPath, side, wrapper, minMs] = process.argv.slice(2)
const { cases, async: asyncList, sweep: sweepPlan } = JSON.parse(readFileSync(inputsPath, 'utf8'))
const asyncNames = asyncList ?? []
const modules = new Map()
// The exports of a module by name. A CommonJS module comes as `default`, whole: an object holding
// them, or the function `module.exports = f` made it, with the others as its properties. An object
// that has a `default` of its own (`exports.default = f`) means that one by the name.
const load = async (path) => {
  if (!modules.has(path)) {
    const loaded = await import(pathToFileURL(path).href)
    const whole = loaded.default
    const names = { ...(whole && (typeof whole === 'object' || typeof whole === 'function') ? whole : {}), ...loaded }
    if (whole && typeof whole === 'object' && typeof whole.default === 'function') names.default = whole.default
    modules.set(path, names)
  }
  return modules.get(path)
}

const wellFormed = s => typeof s.toWellFormed === 'function' ? s.toWellFormed() : s

const thrown = error => ({ error: wellFormed(String(error?.message ?? error)), error_type: errorType(error) })

// A state for state exploration: the instance's own enumerable fields, Maps and Sets in their
// order, an accessor as {$accessor: true} without running its getter (rust-anything's
// SNAPSHOT_JS); the `ignore` fields left out; over 20,000 characters of JSON, its SHA-256.
const withoutAccessors = (v, stack = []) => {
  if (v === null || typeof v !== 'object') return v
  if (stack.includes(v)) return { $cycle: true }
  const next = [...stack, v]
  if (Array.isArray(v)) return v.map(x => withoutAccessors(x, next))
  if (v instanceof Map) return new Map([...v].map(([k, x]) => [withoutAccessors(k, next), withoutAccessors(x, next)]))
  if (v instanceof Set) return new Set([...v].map(x => withoutAccessors(x, next)))
  if (ArrayBuffer.isView(v) || v instanceof Date || v instanceof RegExp || v instanceof Error) return v
  return Object.fromEntries(Object.keys(v).map(k => {
    const d = Object.getOwnPropertyDescriptor(v, k)
    return [k, d && 'value' in d ? withoutAccessors(d.value, next) : { $accessor: true }]
  }))
}
const fieldsOf = (instance, ignore = []) => {
  try {
    const fields = withoutAccessors(instance)
    if (Object.getPrototypeOf(fields) === Object.prototype) for (const k of ignore ?? []) delete fields[k]
    const text = JSON.stringify(enc(fields))
    return text.length <= 20000 ? JSON.parse(text) : { $sha256: createHash('sha256').update(text).digest('hex') }
  } catch {
    return null
  }
}

// A class scenario: construct, then call each method in turn; every step's result is kept. A
// constructor that throws ends the scenario. With `snapshot` set, the instance's fields before
// that call (after the last one when it is the number of calls) come back as `state`.
const runScenario = async (Class, c) => {
  const results = []
  let instance
  let state
  try {
    instance = new Class(...c.ctor.map(dec))
    results.push({ ok: true })
  } catch (error) {
    results.push(thrown(error))
    return { results }
  }
  const stop = captureStdout()
  try {
    for (const [i, call] of c.calls.entries()) {
      if (c.snapshot === i) state = fieldsOf(instance, c.ignore)
      try {
        results.push({ ok: enc(await instance[call.method](...call.args.map(dec))) })
      } catch (error) {
        results.push(thrown(error))
      }
    }
    if (c.snapshot === c.calls.length) state = fieldsOf(instance, c.ignore)
  } finally {
    stop()
  }
  return state === undefined ? { results } : { results, state }
}

// Bench: time whole passes over each function's recorded arguments (decoded once) and each
// class's scenarios, on the original and on the port, until minMs has passed on each side;
// errors count as calls. One line: {"rows": [{"fn", "cases", "original_ns", "go_ns", "speedup"}]}.
const bench = async (originalOnly) => {
  // `bench --baseline` (originalOnly) times the original alone, before there is a port: the port
  // is not loaded and its rows carry no `go_ns` or `speedup`.
  const port = originalOnly ? null : await load(wrapper)
  const byFn = new Map()
  const scenarios = new Map()
  for (const c of cases) {
    const groups = c.class ? scenarios : byFn
    const key = c.class ?? c.fn
    if (!groups.has(key)) groups.set(key, [])
    groups.get(key).push(c)
  }
  const timeAll = async (once, n) => {
    await once()
    let passes = 0
    const start = performance.now()
    do { await once(); passes++ } while (performance.now() - start < Number(minMs))
    return (performance.now() - start) * 1e6 / (passes * n)
  }
  const rows = []
  const quiet = captureStdout()
  try {
    for (const [name, list] of byFn) {
      const original = (await load(list[0].module))[name]
      const go = port?.[name]
      if (typeof original !== 'function' || (!originalOnly && typeof go !== 'function')) continue
      const argsList = list.map(c => c.args.map(dec))
      const pass = asyncNames.includes(name)
        ? fn => async () => { for (const args of argsList) { try { await fn(...args) } catch {} } }
        : fn => () => { for (const args of argsList) { try { fn(...args) } catch {} } }
      const originalNs = await timeAll(pass(original), argsList.length)
      if (originalOnly) { rows.push({ fn: name, cases: argsList.length, original_ns: originalNs }); continue }
      const goNs = await timeAll(pass(go), argsList.length)
      rows.push({ fn: name, cases: argsList.length, original_ns: originalNs, go_ns: goNs, speedup: originalNs / goNs })
    }
    // Classes: whole scenarios, construct, then every call.
    const play = (Class, list) => () => {
      for (const c of list) {
        try {
          const instance = new Class(...c.ctor.map(dec))
          for (const call of c.calls) {
            try { instance[call.method](...call.args.map(dec)) } catch {}
          }
        } catch {}
      }
    }
    for (const [name, list] of scenarios) {
      const original = (await load(list[0].module))[name]
      const go = port?.[name]
      if (typeof original !== 'function' || (!originalOnly && typeof go !== 'function')) continue
      const originalNs = await timeAll(play(original, list), list.length)
      if (originalOnly) { rows.push({ fn: `class ${name}`, cases: list.length, original_ns: originalNs }); continue }
      const goNs = await timeAll(play(go, list), list.length)
      rows.push({ fn: `class ${name}`, cases: list.length, original_ns: originalNs, go_ns: goNs, speedup: originalNs / goNs })
    }
  } finally {
    quiet()
  }
  emit({ rows })
}

// Sweep (`bench --batch-sweep`): for each batch size, paired trials of the original called once
// per item against the port's batch class built over the same items and run once. `cases` are
// the calls of one function that share their other arguments; the sweep plan says which argument
// is the item, the batch class, the sizes and how long each timing runs. Items repeat when a size
// is larger than the recording. The batch is built inside the timing: a one-shot caller pays for
// handing the items over. One line: {"rows": [{"size", "original_ns": [..], "batch_ns": [..]}]}.
const sweep = async (plan) => {
  const port = await load(wrapper)
  const Batch = port[plan.class]
  const original = (await load(cases[0].module))[plan.fn]
  if (typeof Batch !== 'function') throw new Error(`the port module has no ${plan.class}: run \`refresh\` and build it`)
  if (typeof original !== 'function') throw new Error(`the original has no function ${plan.fn}`)
  const first = cases[0].args.map(dec)
  const others = first.filter((_, i) => i !== plan.item)
  const pool = cases.map(c => dec(c.args[plan.item]))
  const withItem = (item) => { const a = others.slice(); a.splice(plan.item, 0, item); return a }
  const timeAll = (once, n) => {
    once()
    let passes = 0
    const start = performance.now()
    do { once(); passes++ } while (performance.now() - start < plan.trial_ms)
    return (performance.now() - start) * 1e6 / (passes * n)
  }
  const rows = []
  const quiet = captureStdout()
  try {
    for (const size of plan.sizes) {
      const items = Array.from({ length: size }, (_, i) => pool[i % pool.length])
      const row = { size, original_ns: [], batch_ns: [] }
      for (let t = 0; t < plan.trials; t++) {
        row.original_ns.push(timeAll(() => { for (const item of items) { try { original(...withItem(item)) } catch {} } }, size))
        row.batch_ns.push(timeAll(() => { try { new Batch(items).run(...others) } catch {} }, size))
      }
      rows.push(row)
    }
  } finally {
    quiet()
  }
  emit({ rows })
}

if (side === 'bench' || side === 'baseline') {
  await bench(side === 'baseline')
  process.exit(0)
}
if (side === 'sweep') {
  await sweep(sweepPlan)
  process.exit(0)
}

for (const [index, c] of cases.entries()) {
  const mod = await load(side === 'port' ? wrapper : c.module)
  // The per-case time limit runs from here: importing the module is not the call.
  emit({ start: index })
  pinCase(index)
  if (c.class) {
    const Class = mod[c.class]
    if (typeof Class !== 'function') {
      emit({ i: index, missing: true })
      continue
    }
    emit({ i: index, ...(await runScenario(Class, c)) })
    continue
  }
  const fn = mod[c.fn]
  if (typeof fn !== 'function') {
    emit({ i: index, missing: true })
    continue
  }
  const args = c.args.map(dec)
  const before = JSON.stringify(encodeArgs(args))
  const stop = captureStdout()
  let result
  let called
  let ok = false
  try {
    called = await fn(...args)
    ok = true
  } catch (error) {
    result = thrown(error)
  }
  const printed = wellFormed(stop())
  if (ok) {
    try {
      result = { ok: enc(called) }
    } catch (error) {
      emit({ i: index, unencodable: wellFormed(String(error?.message ?? error)) })
      continue
    }
  }
  let after
  try {
    after = encodeArgs(args)
  } catch (error) {
    emit({ i: index, unencodable: wellFormed(String(error?.message ?? error)) })
    continue
  }
  if (JSON.stringify(after) !== before) result.args_after = after
  if (printed) result.stdout = printed
  result.now = { args_after: after }
  result.i = index
  emit(result)
}
