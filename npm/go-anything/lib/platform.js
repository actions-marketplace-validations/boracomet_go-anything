'use strict'
// Which release asset fits this machine. The keys and the asset names are the ones
// .github/workflows/release.yml writes: go-anything-v<version>-<key>.tar.gz (.zip on Windows) and
// SHA256SUMS beside them.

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

function archiveName(version, key) {
  return `go-anything-v${version}-${key}.${key.startsWith('win32') ? 'zip' : 'tar.gz'}`
}

// Where the binaries of a release are. GO_ANYTHING_DOWNLOAD_BASE replaces the GitHub release of
// this version (a mirror, or a test server): the folder that holds the archives and SHA256SUMS.
function downloadBase(version, env = process.env) {
  const base = env.GO_ANYTHING_DOWNLOAD_BASE
  if (base) return base.replace(/\/+$/, '')
  return `https://github.com/boracomet/go-anything/releases/download/v${version}`
}

module.exports = { KEYS, platform, exeName, archiveName, downloadBase }
