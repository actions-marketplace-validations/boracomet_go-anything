// go-anything record --from-tests: removed when the tests finish.
/* c8 ignore start */
/* istanbul ignore next */
{
  const __gaFs = globalThis.process?.getBuiltinModule?.('node:fs')
  const __gaOut = globalThis.process?.env?.GO_ANYTHING_CAPTURE
  const __gaMaxSeen = __MAX_SEEN__
  const __gaMaxSeenBytes = __MAX_SEEN_BYTES__
  const __gaState = (() => {
    const key = globalThis.Symbol.for('go-anything.capture')
    const cur = globalThis[key]
    if (cur && cur.out === __gaOut) return cur
    const rawCap = globalThis.Number(globalThis.process?.env?.GO_ANYTHING_CAPTURE_MAX_BYTES)
    const cap = globalThis.Number.isFinite(rawCap) && rawCap > 0 ? rawCap : __DEFAULT_CAP__
    const next = { out: __gaOut, fd: null, cap, capped: false, seen: new globalThis.Map(), seenBytes: 0 }
    if (globalThis.process?.once) {
      globalThis.process.once('exit', () => {
        if (next.fd !== null) {
          try { __gaFs?.closeSync(next.fd) } catch {}
          next.fd = null
        }
      })
    }
    globalThis[key] = next
    return next
  })()
  const __gaOpen = () => {
    if (__gaState.fd === null) __gaState.fd = __gaFs.openSync(__gaOut, 'a')
    return __gaState.fd
  }
  // The built-in name of a typed array, which a subclass cannot change.
  const __gaTypedName = globalThis.Object.getOwnPropertyDescriptor(globalThis.Object.getPrototypeOf(globalThis.Uint8Array.prototype), globalThis.Symbol.toStringTag).get
__CODEC__
  const __gaWrap = (name, orig) => {
    if (!__gaFs || !__gaOut || typeof orig !== 'function') return orig
    const wrapped = function (...args) {
      if (!__gaState.capped) {
        try {
          const line = globalThis.JSON.stringify({ fn: name, args: globalThis.Array.from(args, a => __gaEnc(a)) })
          let seen = __gaState.seen.get(name)
          if (!seen) {
            seen = new globalThis.Set()
            __gaState.seen.set(name, seen)
          }
          if (!seen.has(line)) {
            const buf = globalThis.Buffer.from(line + '\n', 'utf8')
            if (seen.size < __gaMaxSeen && __gaState.seenBytes < __gaMaxSeenBytes) {
              seen.add(line)
              __gaState.seenBytes += buf.length
            }
            const fd = __gaOpen()
            if (__gaFs.fstatSync(fd).size + buf.length > __gaState.cap) {
              __gaState.capped = true
              __gaFs.writeSync(fd, '{"__ga_capped":true}\n')
            } else {
              __gaFs.writeSync(fd, buf)
            }
          }
        } catch {}
      }
      return new.target ? globalThis.Reflect.construct(orig, args, new.target) : orig.apply(this, args)
    }
    if (typeof exports === 'object' && exports !== null) {
      for (const key of [name, 'default']) if (exports[key] === orig) exports[key] = wrapped
    }
    return wrapped
  }
__WRAPS__}
/* c8 ignore stop */
