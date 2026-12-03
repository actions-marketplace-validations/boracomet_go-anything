'use strict'
// npm runs this after installing the package. A failure is reported and does not fail the install:
// the command downloads the binary again the first time it runs. GO_ANYTHING_SKIP_DOWNLOAD=1 skips it.
const { install, binaryPath } = require('./install.js')
const { platform } = require('./platform.js')
const fs = require('node:fs')

async function main() {
  if (process.env.GO_ANYTHING_SKIP_DOWNLOAD) return
  const { key } = platform()
  if (fs.existsSync(binaryPath(key))) return
  try {
    await install({ log: (line) => console.error(line) })
  } catch (error) {
    console.error(`go-anything: ${error.message}\ngo-anything: the binary was not installed; the go-anything command will try again when it runs.`)
  }
}

main()
