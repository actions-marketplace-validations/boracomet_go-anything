#!/usr/bin/env node
'use strict'
// Runs the go-anything binary of this package's version, downloading it first when postinstall did
// not (npm with install scripts off, or an install that was offline).
// GO_ANYTHING_BINARY runs another binary instead.
const fs = require('node:fs')
const { spawnSync } = require('node:child_process')
const { install, binaryPath } = require('../lib/install.js')
const { platform } = require('../lib/platform.js')

async function main() {
  let bin = process.env.GO_ANYTHING_BINARY
  if (!bin) {
    const { key, unsupported } = platform()
    if (unsupported) {
      console.error(`go-anything: ${unsupported}.\nBuild it from source instead: go install github.com/boracomet/go-anything/cmd/go-anything@latest`)
      process.exit(1)
    }
    bin = binaryPath(key)
    if (!fs.existsSync(bin)) {
      try {
        bin = await install({ log: (line) => console.error(line) })
      } catch (error) {
        console.error(`go-anything: ${error.message}`)
        process.exit(1)
      }
    }
  }
  const result = spawnSync(bin, process.argv.slice(2), { stdio: 'inherit' })
  if (result.error) {
    console.error(`go-anything: ${result.error.message}`)
    process.exit(1)
  }
  if (result.signal) process.kill(process.pid, result.signal)
  process.exit(result.status ?? 1)
}

main()
