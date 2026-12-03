'use strict'
// Puts the go-anything binary of this package's version in binaries/<key>/: downloads the archive
// of that release for this platform and SHA256SUMS, checks the archive against its checksum, and
// unpacks it. Nothing is kept when the checksum is missing or wrong.
//
// SHA256SUMS comes from the same release as the archive, so the check catches a damaged or cut
// short download, not a release that someone replaced.

const crypto = require('node:crypto')
const fs = require('node:fs')
const http = require('node:http')
const https = require('node:https')
const os = require('node:os')
const path = require('node:path')
const { spawnSync } = require('node:child_process')
const { platform, exeName, archiveName, downloadBase } = require('./platform.js')

const root = path.join(__dirname, '..')
const version = require('../package.json').version

function binaryPath(key) {
  return path.join(root, 'binaries', key, exeName(key))
}

function get(url, redirects = 5) {
  return new Promise((resolve, reject) => {
    const client = url.startsWith('https:') ? https : url.startsWith('http:') ? http : null
    if (!client) return reject(new Error(`cannot download ${url}: only http and https`))
    client
      .get(url, { headers: { 'user-agent': 'go-anything-npm' } }, (res) => {
        if (res.statusCode >= 300 && res.statusCode < 400 && res.headers.location) {
          res.resume()
          if (redirects === 0) return reject(new Error(`too many redirects from ${url}`))
          return resolve(get(new URL(res.headers.location, url).href, redirects - 1))
        }
        if (res.statusCode !== 200) {
          res.resume()
          return reject(new Error(`${url}: HTTP ${res.statusCode}`))
        }
        const chunks = []
        res.on('data', (chunk) => chunks.push(chunk))
        res.on('end', () => resolve(Buffer.concat(chunks)))
        res.on('error', reject)
      })
      .on('error', reject)
  })
}

// The checksum SHA256SUMS lists for a file: lines of `<hex>  <name>` (`*` before the name marks
// binary mode).
function checksumOf(sums, name) {
  for (const line of sums.split(/\r?\n/)) {
    const m = /^([0-9a-fA-F]{64})\s+\*?(.+)$/.exec(line.trim())
    if (m && m[2] === name) return m[1].toLowerCase()
  }
  return null
}

async function install({ log = () => {} } = {}) {
  if (/^0\.0\.0(-|$)/.test(version)) {
    throw new Error(`this is a development checkout of the package (version ${version}): no release has that version, so there is no binary to download. Set GO_ANYTHING_BINARY to a binary you built, or install a released version`)
  }
  const { key, unsupported } = platform()
  if (unsupported) throw new Error(`${unsupported}. Build go-anything from source instead: go install github.com/boracomet/go-anything/cmd/go-anything@v${version}`)
  const base = downloadBase(version)
  const archive = archiveName(version, key)
  log(`go-anything: downloading ${archive} from ${base}`)
  const [data, sums] = await Promise.all([get(`${base}/${archive}`), get(`${base}/SHA256SUMS`)])
  const want = checksumOf(sums.toString('utf8'), archive)
  if (!want) throw new Error(`SHA256SUMS of the release does not list ${archive}: refusing to install an archive nothing vouches for`)
  const got = crypto.createHash('sha256').update(data).digest('hex')
  if (got !== want) throw new Error(`${archive} does not match SHA256SUMS (got ${got}, expected ${want}): nothing was installed`)

  const work = fs.mkdtempSync(path.join(os.tmpdir(), 'go-anything-npm-'))
  try {
    const file = path.join(work, archive)
    fs.writeFileSync(file, data)
    // bsdtar (Windows 10 and later, macOS) and GNU tar both read these archives.
    const untar = spawnSync('tar', ['-xf', file, '-C', work], { encoding: 'utf8' })
    if (untar.error || untar.status !== 0) {
      throw new Error(`could not unpack ${archive} with tar: ${untar.error ? untar.error.message : untar.stderr}`)
    }
    const unpacked = path.join(work, archive.replace(/\.(tar\.gz|zip)$/, ''), exeName(key))
    if (!fs.existsSync(unpacked)) throw new Error(`${archive} holds no ${exeName(key)}`)
    const dest = binaryPath(key)
    fs.mkdirSync(path.dirname(dest), { recursive: true })
    const staged = `${dest}.${process.pid}`
    fs.copyFileSync(unpacked, staged)
    fs.chmodSync(staged, 0o755)
    fs.renameSync(staged, dest)
    return dest
  } finally {
    fs.rmSync(work, { recursive: true, force: true })
  }
}

module.exports = { install, binaryPath, checksumOf, version }
