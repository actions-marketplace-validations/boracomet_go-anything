'use strict'
// Which platform package fits this machine. The keys are the ones .github/workflows/release.yml
// builds, and each has an optional package go-anything-<key> holding its binary.

const KEYS = ['linux-x64', 'linux-arm64', 'darwin-arm64', 'darwin-x64', 'win32-x64']

// The key of this machine, and why there is no binary for it when there is none. The Linux
// binaries link glibc, so musl (Alpine) has none.
function platform(proc = process) {
  const key = `${proc.platform}-${proc.arch}`
  if (proc.platform === 'linux') {
    let glibc = true
    try {
      glibc = Boolean(proc.report.getReport().header.glibcVersionRuntime)
    } catch {}
    if (!glibc) return { key, unsupported: 'the Linux binaries need glibc (this looks like musl)' }
  }
  if (!KEYS.includes(key)) {
    return { key, unsupported: `there is no binary for ${key} (built for ${KEYS.join(', ')})` }
  }
  return { key }
}

function exeName(key) {
  return key.startsWith('win32') ? 'go-anything.exe' : 'go-anything'
}

function packageName(key) {
  return `go-anything-${key}`
}

module.exports = { KEYS, platform, exeName, packageName }
