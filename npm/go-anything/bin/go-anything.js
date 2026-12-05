#!/usr/bin/env node
'use strict'
// Runs the go-anything binary of the platform package npm installed beside this one
// (go-anything-<platform>, an optional dependency). Nothing is downloaded.
// GO_ANYTHING_BINARY runs another binary instead.
const fs = require('node:fs')
const path = require('node:path')
const { spawnSync } = require('node:child_process')
const { platform, exeName, packageName } = require('../lib/platform.js')

const install = 'go install github.com/boracomet/go-anything/cmd/go-anything@latest'

function find() {
  const { key, unsupported } = platform()
  if (unsupported) return { error: `go-anything: ${unsupported}.\nBuild it from source instead: ${install}` }
  const name = packageName(key)
  try {
    const dir = path.dirname(require.resolve(`${name}/package.json`))
    const bin = path.join(dir, exeName(key))
    if (fs.existsSync(bin)) return { bin }
    return { error: `go-anything: ${name} is installed but holds no ${exeName(key)}; install go-anything again.` }
  } catch {}
  return {
    error:
      `go-anything: the binary package ${name} is not installed. It is an optional dependency, so ` +
      '--omit=optional, --no-optional or an install from another platform skips it; install ' +
      `go-anything again without that, or build it from source: ${install}`,
  }
}

let bin = process.env.GO_ANYTHING_BINARY
if (!bin) {
  const found = find()
  if (found.error) {
    console.error(found.error)
    process.exit(1)
  }
  bin = found.bin
}
const result = spawnSync(bin, process.argv.slice(2), { stdio: 'inherit' })
if (result.error) {
  console.error(`go-anything: ${result.error.message}`)
  process.exit(1)
}
if (result.signal) process.kill(process.pid, result.signal)
process.exit(result.status ?? 1)
