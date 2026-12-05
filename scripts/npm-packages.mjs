#!/usr/bin/env node
// Builds the npm packages of a release from its archives:
//
//   node scripts/npm-packages.mjs <version> <archives-dir> <out-dir>
//
// <archives-dir> holds go-anything-v<version>-<key>.tar.gz (.zip for win32-x64) for the five keys,
// as .github/workflows/release.yml uploads them. <out-dir> is emptied and gets one package per
// platform (go-anything-<key>: the binary, os/cpu set so that npm installs it only there) and the
// main package go-anything (npm/go-anything with this version and an optional dependency on each).
// It prints the package folders, platform packages first, in the order to publish them.
import fs from 'node:fs'
import os from 'node:os'
import path from 'node:path'
import { spawnSync } from 'node:child_process'
import { fileURLToPath } from 'node:url'

const root = path.join(path.dirname(fileURLToPath(import.meta.url)), '..')
const [version, archives, outDir] = process.argv.slice(2).map((a, i) => (i === 0 ? a.replace(/^v/, '') : a))
if (!version || !archives || !outDir) {
  console.error('usage: node scripts/npm-packages.mjs <version> <archives-dir> <out-dir>')
  process.exit(2)
}
if (!/^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]+)?$/.test(version)) {
  console.error(`not a version: ${version}`)
  process.exit(2)
}

const platforms = ['darwin-arm64', 'darwin-x64', 'linux-arm64', 'linux-x64', 'win32-x64']
const notices = ['LICENSE-MIT', 'NOTICE']

function unpack(file, into) {
  // GNU tar reads no zip; unzip, then bsdtar (macOS, Windows), read it.
  const tries = file.endsWith('.zip')
    ? [['unzip', ['-q', file, '-d', into]], ['tar', ['-xf', file, '-C', into]]]
    : [['tar', ['-xzf', file, '-C', into]]]
  let last = ''
  for (const [cmd, args] of tries) {
    const r = spawnSync(cmd, args, { encoding: 'utf8' })
    if (!r.error && r.status === 0) return
    last = r.error ? r.error.message : r.stderr
  }
  throw new Error(`could not unpack ${file}: ${last}`)
}

fs.rmSync(outDir, { recursive: true, force: true })
fs.mkdirSync(outDir, { recursive: true })
const work = fs.mkdtempSync(path.join(os.tmpdir(), 'go-anything-npm-'))
const mainDir = path.join(outDir, 'go-anything')
fs.cpSync(path.join(root, 'npm', 'go-anything'), mainDir, {
  recursive: true,
  filter: (src) => !src.endsWith('.tgz') && path.basename(src) !== 'node_modules',
})
const main = JSON.parse(fs.readFileSync(path.join(mainDir, 'package.json'), 'utf8'))
delete main.private
main.version = version
main.optionalDependencies = {}

const dirs = []
try {
  for (const key of platforms) {
    const [osName, cpu] = key.split('-')
    const exe = osName === 'win32' ? 'go-anything.exe' : 'go-anything'
    const base = `go-anything-v${version}-${key}`
    const archive = path.join(archives, base + (osName === 'win32' ? '.zip' : '.tar.gz'))
    if (!fs.existsSync(archive)) throw new Error(`missing archive for ${key}: ${archive}`)
    unpack(archive, work)
    const from = path.join(work, base, exe)
    if (!fs.existsSync(from)) throw new Error(`${archive} holds no ${base}/${exe}`)
    const name = `go-anything-${key}`
    const dir = path.join(outDir, name)
    fs.mkdirSync(dir, { recursive: true })
    fs.copyFileSync(from, path.join(dir, exe))
    fs.chmodSync(path.join(dir, exe), 0o755)
    for (const f of notices) fs.copyFileSync(path.join(root, f), path.join(dir, f))
    const pkg = {
      name,
      version,
      description: `The ${key} binary of go-anything. Install go-anything instead: npm picks this package for you.`,
      license: main.license,
      repository: main.repository,
      os: [osName],
      cpu: [cpu],
      files: [exe, ...notices],
    }
    if (osName === 'linux') pkg.libc = ['glibc']
    fs.writeFileSync(path.join(dir, 'package.json'), JSON.stringify(pkg, null, 2) + '\n')
    fs.writeFileSync(
      path.join(dir, 'README.md'),
      `# ${name}\n\nThe ${key} binary of [go-anything](https://github.com/boracomet/go-anything). ` +
        'Install `go-anything` instead; npm installs the package for your platform.\n',
    )
    main.optionalDependencies[name] = version
    dirs.push(dir)
  }
} catch (error) {
  console.error(error.message)
  process.exit(1)
} finally {
  fs.rmSync(work, { recursive: true, force: true })
}

fs.writeFileSync(path.join(mainDir, 'package.json'), JSON.stringify(main, null, 2) + '\n')
for (const dir of [...dirs, mainDir]) console.log(dir)
