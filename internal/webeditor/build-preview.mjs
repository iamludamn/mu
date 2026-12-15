// An MCP App is a single offline resource. Use the editor's own @font-face
// rules, but subset the two large Han fonts so the UI fits in a tool host.
import {build} from 'esbuild'
import {readFile, writeFile} from 'node:fs/promises'
import subsetFont from 'subset-font'

const fonts = '../theme/fonts/'
const bytes = []
// Keep both weights of GB 2312 level one and punctuation. Additional
// characters use the system fallback. The whole HTML must fit T3's 5 MiB cap.
for (let row = 0xa1; row <= 0xd7; ++row) {
  for (let col = 0xa1; col <= 0xfe; ++col) bytes.push(row, col)
}
const han = new TextDecoder('gb18030').decode(Uint8Array.from(bytes))
const result = await build({
  entryPoints:['mcp-preview.js'], bundle:true, minify:true, format:'iife', target:'es2022',
  pure:['console.debug'], legalComments:'inline', outfile:'../backend/preview/app.js',
  external:['./fonts/*'], write:false,
})
const shell = await readFile('../backend/preview/index.html', 'utf8')
let size = Buffer.byteLength(shell.replace('/*styles*/', '').replace('/*app*/', ''))
for (const file of result.outputFiles) {
  if (file.path.endsWith('.js')) {
    size += file.contents.byteLength
    await writeFile(file.path, file.contents)
    continue
  }
  let css = file.text
  for (const [rule, name] of css.matchAll(/url\(\.\/fonts\/([\w.-]+)\) format\([^)]+\)/g)) {
    let data = await readFile(fonts + name)
    if (name.endsWith('.otf')) {
      data = await subsetFont(data, name.startsWith('SourceHan') ? han : undefined,
        {targetFormat:'woff2', keepAllGlyphs:!name.startsWith('SourceHan')})
    }
    css = css.replace(rule, 'url(data:font/woff2;base64,' + data.toString('base64') + ') format("woff2")')
  }
  if (css.includes('./fonts/')) throw Error('Unbundled Mu font')
  for (const license of ['Inter-OFL.txt', 'SourceHanSans-OFL.txt']) {
    css += '\n/* ' + await readFile(fonts + license, 'utf8') + ' */'
  }
  size += Buffer.byteLength(css)
  await writeFile(file.path, css)
}
if (size > 5 * 1024 * 1024) throw Error(`MCP App exceeds 5 MiB (${size} bytes)`)
