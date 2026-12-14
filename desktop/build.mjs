import { execFileSync } from 'node:child_process'
import { copyFile, mkdir, mkdtemp, readFile, readdir, rename, rm, writeFile } from 'node:fs/promises'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import { parseArgs } from 'node:util'
import { packager } from '@electron/packager'

const desktop = path.dirname(fileURLToPath(import.meta.url))
const repo = path.dirname(desktop)
const app = JSON.parse(await readFile(path.join(repo, 'mygo.json'), 'utf8'))
const pkg = JSON.parse(await readFile(path.join(desktop, 'package.json'), 'utf8'))
const python = process.env.PYTHON || (process.platform === 'win32' ? 'python' : 'python3')
const output = path.join(repo, 'dist', 'electron')

const { values, positionals } = parseArgs({
  allowPositionals: true,
  options: {
    platform: { type: 'string', default: process.platform },
    arch: { type: 'string', default: process.arch },
    unpacked: { type: 'boolean', default: false },
  },
})
const [operation] = positionals
const { platform, arch } = values
if (positionals.length !== 1 || !['helper', 'package'].includes(operation)) {
  throw new Error('Usage: node build.mjs helper|package [--platform darwin|linux|win32] [--arch x64|arm64] [--unpacked]')
}
if (!['darwin', 'linux', 'win32'].includes(platform) || !['x64', 'arm64'].includes(arch)) {
  throw new Error(`Unsupported target: ${platform}-${arch}`)
}
if (operation === 'package' && platform === 'darwin' && process.platform !== 'darwin') {
  throw new Error('Build macOS packages on a Mac so the app and its helpers can be signed.')
}

function run(program, args, options = {}) {
  execFileSync(program, args, { cwd: repo, stdio: 'inherit', ...options })
}

async function buildHelper(directory) {
  await mkdir(directory, { recursive: true })
  if (platform === 'darwin' && process.platform === 'darwin') {
    const headers = path.resolve(process.execPath, '../../include/node')
    run('xcrun', ['clang', '-arch', arch === 'x64' ? 'x86_64' : arch, '-fobjc-arc', '-mmacosx-version-min=12.0',
      '-bundle', '-undefined', 'dynamic_lookup', '-framework', 'AppKit', '-I', headers,
      'desktop/titlebar.m', '-o', path.join(directory, 'titlebar.node')])
  }
  run(python, ['scripts/build-web.py'])
  const binary = path.join(directory, platform === 'win32' ? 'mu-workspace.exe' : 'mu-workspace')
  const flags = ['-s', '-w', ...Object.entries({
    packageIdentifier: app.identifier, packageName: app.name, packageVersion: app.version,
  }).map(([name, value]) => `-X github.com/egoist/mygo.${name}=${value}`)]
  run('go', ['build', '-trimpath', '-ldflags', flags.join(' '), '-o', binary, './cmd/app'], {
    env: {
      ...process.env, CGO_ENABLED: '0',
      GOOS: platform === 'win32' ? 'windows' : platform,
      GOARCH: arch === 'x64' ? 'amd64' : 'arm64',
    },
  })
  console.log(binary)
}

async function archive(directory) {
  const name = `Mu-${app.version}-${platform}-${arch}.${platform === 'linux' ? 'tar.gz' : 'zip'}`
  const destination = path.join(output, name)
  const staging = await mkdtemp(path.join(output, '.archive-'))
  const temporary = path.join(staging, name)
  try {
    if (platform === 'darwin') {
      run('ditto', ['-c', '-k', '--sequesterRsrc', '--keepParent', path.join(directory, 'Mu.app'), temporary])
    } else if (platform === 'linux') {
      run('tar', ['-czf', temporary, '-C', output, path.basename(directory)])
    } else {
      run(python, ['-m', 'zipfile', '-c', temporary, path.basename(directory)], { cwd: output })
    }
    await rename(temporary, destination)
    console.log(destination)
  } finally {
    await rm(staging, { recursive: true, force: true })
  }
}

async function buildPackage() {
  await mkdir(output, { recursive: true })
  const staging = await mkdtemp(path.join(output, '.build-'))
  try {
    const source = path.join(staging, 'app')
    const bin = path.join(staging, 'bin')
    await mkdir(source)
    await buildHelper(bin)
    // Only the runtime scripts belong in app.asar. Dependencies are build/test tools.
    for (const entry of await readdir(desktop)) {
      if (entry.endsWith('.cjs') && !entry.endsWith('.test.cjs')) {
        await copyFile(path.join(desktop, entry), path.join(source, entry))
      }
    }
    await writeFile(path.join(source, 'package.json'), JSON.stringify({
      name: pkg.name, productName: app.name, version: app.version,
      description: pkg.description, main: pkg.main,
    }))
    const signing = platform === 'darwin' ? {
      // Ad-hoc signatures have no Team ID. The hardened browser and helpers
      // need to load the bundled Electron Framework even without a team match.
      osxSign: {
        identity: '-', identityValidation: false, preAutoEntitlements: false,
        optionsForFile(file) {
          // The plugin helper already has its own compatible entitlements.
          if (file.endsWith('.app') && !file.endsWith(' (Plugin).app')) {
            return {
              timestamp: 'none',
              entitlements: ['com.apple.security.cs.allow-jit', 'com.apple.security.cs.disable-library-validation'],
            }
          }
          return { timestamp: 'none' }
        },
      },
    } : {}
    const [directory] = await packager({
      dir: source, out: output, tmpdir: path.join(staging, 'work'), name: app.name, appVersion: app.version,
      win32metadata: { CompanyName: app.name },
      appBundleId: app.identifier, appCategoryType: 'public.app-category.productivity',
      platform, arch, asar: true, prune: false, overwrite: true,
      electronVersion: pkg.devDependencies.electron,
      download: {
        checksums: JSON.parse(await readFile(path.join(desktop, 'node_modules/electron/checksums.json'), 'utf8')),
      },
      icon: platform === 'linux' ? undefined : path.join(desktop, 'icons', platform === 'darwin' ? 'mu.icns' : 'mu.ico'),
      extraResource: [bin, path.join(repo, 'assets', 'icon.png')],
      ...signing,
    })
    if (platform === 'darwin') {
      const bundle = path.join(directory, 'Mu.app')
      run('codesign', ['--verify', '--deep', '--strict', bundle])
      run(python, [path.join(desktop, 'test', 'packaged-mac.py'), bundle])
    }
    console.log(directory)
    if (!values.unpacked) await archive(directory)
  } finally {
    await rm(staging, { recursive: true, force: true })
  }
}

if (operation === 'helper') await buildHelper(path.join(repo, 'bin'))
else await buildPackage()
