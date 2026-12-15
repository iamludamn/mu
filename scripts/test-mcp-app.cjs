// After build-web.py and go build -o bin/mdnote ./cmd/app, run with the
// same NODE_PATH and Chromium executable as test-web-sync.cjs.
const assert = require('node:assert/strict')
const fs = require('node:fs/promises')
const os = require('node:os')
const path = require('node:path')
const {createRequire} = require('node:module')
const {chromium} = require('playwright-core')
const editor = path.resolve(__dirname, '../internal/webeditor')
const fromEditor = createRequire(path.join(editor, 'package.json'))
const {Client} = fromEditor('@modelcontextprotocol/client')
const {StdioClientTransport} = fromEditor('@modelcontextprotocol/client/stdio')
const esbuild = fromEditor('esbuild')

async function preview(home, markdown) {
  const config = path.join(home, process.platform === 'darwin' ? 'Library/Application Support' : '.config', 'Mu')
  await fs.mkdir(config, {recursive:true})
  await fs.writeFile(path.join(config, 'sync.json'), JSON.stringify({directory:home, server:'https://offline.invalid'}))
  await fs.writeFile(path.join(config, 'sync.token'), 'offline-test', {mode:0o600})
  const client = new Client({name:'mu-test', version:'1'}, {capabilities:{extensions:{
    'io.modelcontextprotocol/ui':{mimeTypes:['text/html;profile=mcp-app']},
  }}})
  try {
    await client.connect(new StdioClientTransport({
      command:process.argv[3] || path.resolve(__dirname, '../bin/mdnote'), args:['-mcp'],
      env:{HOME:home, XDG_CONFIG_HOME:path.join(home, '.config')},
    }))
    const tool = (await client.listTools()).tools.find(t => t.name === 'preview_note')
    const uri = tool._meta.ui.resourceUri
    assert.match(uri, /^ui:\/\//)
    const [resource] = (await client.readResource({uri})).contents
    assert.equal(resource.mimeType, 'text/html;profile=mcp-app')
    const result = await client.callTool({name:tool.name, arguments:{markdown}})
    assert.equal(result.structuredContent.markdown, markdown)
    assert.equal(result.content[0].text, markdown)
    console.log(tool.name, uri, resource.mimeType, Buffer.byteLength(resource.text), 'bytes')
    return {resource:resource.text, result}
  } finally { await client.close() }
}

async function main() {
  const home = await fs.mkdtemp(path.join(os.tmpdir(), 'mu-app-'))
  const markdown = [
    '# 下雨天的散步指南',
    '雨停后，从 **梧桐树下** 出发。沿着河岸走到旧书店，听屋檐的水一滴滴落下来。',
    '## 沿途停三次',
    '| 地点 | 做一件小事 |\n| --- | --- |\n| 石桥 | 看水面上的倒影 |\n| 旧书店 | 翻一本陌生的诗集 |\n| 咖啡馆 | 给明天的自己写句话 |',
    '> 不必走得太远，换条路回家就好。',
  ].join('\n\n')
  try {
    const {resource, result} = await preview(home, markdown)
    const {outputFiles} = await esbuild.build({
      stdin:{contents:"export {AppBridge, PostMessageTransport} from '@modelcontextprotocol/ext-apps/app-bridge'", resolveDir:editor},
      bundle:true, minify:true, write:false, globalName:'MCP', pure:['console.debug'],
    })
    const browser = await chromium.launch({executablePath:process.argv[2], headless:true})
    try {
      const page = await browser.newPage({viewport:{width:710,height:760}})
      page.setDefaultTimeout(5000)
      const errors = []
      page.on('pageerror', e => errors.push(e.message))
      page.on('console', m => { if (m.type() === 'error') console.error(m.text().slice(0,200)) })
      await page.route('**/*', route => {errors.push(route.request().url()); return route.abort()})
      await page.route('https://host.invalid/', route => route.fulfill({contentType:'text/html', body:'<!doctype html><style>body{margin:0}iframe{width:100%;border:0;display:block}</style><iframe sandbox="allow-scripts"></iframe>'}))
      await page.goto('https://host.invalid/')
      await page.addScriptTag({content:outputFiles[0].text})
      await page.evaluate(async ({resource, result}) => {
        const frame = document.querySelector('iframe')
        const bridge = new MCP.AppBridge(null, {name:'mu-test',version:'1'}, {message:{text:{}}}, {hostContext:{theme:'light'}})
        bridge.onsizechange = ({height}) => {frame.style.height = height + 'px'}
        bridge.onmessage = async ({content}) => {window.reply = content[0].text; return {}}
        bridge.oninitialized = async () => {
          await bridge.sendToolInput({arguments:{markdown:result.structuredContent.markdown}})
          await bridge.sendToolResult(result)
        }
        await bridge.connect(new MCP.PostMessageTransport(frame.contentWindow, frame.contentWindow))
        window.bridge = bridge
        frame.srcdoc = resource
      }, {resource, result})
      const app = page.frameLocator('iframe')
      const body = app.locator('.mu-workspace > .mu-sheet > .mu-editor-parent .cm-content')
      await body.locator('.mu-md-h1').waitFor()
      assert.equal(await body.locator('.mu-md-h1').innerText(), '下雨天的散步指南')
      assert.equal(await body.locator('.mu-table-row:not(.mu-table-separator)').count(), 4)
      assert.equal(await body.getAttribute('contenteditable'), 'false')
      await body.evaluate(async el => {
        const doc = el.ownerDocument
        await doc.fonts.ready
        await new Promise(resolve => requestAnimationFrame(() => requestAnimationFrame(resolve)))
      })
      assert.equal(await body.evaluate(el => Array.from(el.ownerDocument.fonts).filter(f => f.family.includes('Mu Han') && f.status === 'loaded').length), 2)
      const trace = process.env.MU_TRACE
      if (trace) {
        await fs.writeFile(path.join(trace,'result.json'), JSON.stringify(result))
        await fs.writeFile(path.join(trace,'app.html'), resource)
        await fs.writeFile(path.join(trace,'bridge.js'), outputFiles[0].text)
        await page.locator('iframe').screenshot({path:path.join(trace, 'preview.png')})
      }
      await body.locator('.mu-md-strong').first().selectText()
      await app.getByRole('button',{name:'请 AI 解释选段'}).click()
      await page.waitForFunction(() => window.reply)
      const text = await page.evaluate(() => window.reply)
      assert.ok(text.includes('梧桐树下') && !text.includes('咖啡馆'))
      console.log('Mu editor, fonts, selection and ui/message passed')
      await page.setViewportSize({width:340,height:760})
      await page.evaluate(() => window.bridge.setHostContext({theme:'dark'}))
      await body.locator('.mu-table-head').waitFor()
      assert.ok(await app.locator('body').evaluate(el => el.scrollWidth <= el.clientWidth))
      const render = markdown => page.evaluate(markdown => window.bridge.sendToolResult({
        structuredContent:{markdown}, content:[{type:'text',text:markdown}],
      }), markdown)
      await render('- [ ] [散步](https://example.invalid/)\n\n' + '沿着河岸走。\n\n'.repeat(200))
      assert.ok(await body.locator('.mu-md-task').isDisabled())
      assert.equal(await body.locator('.mu-link-target').innerText(), '散步')
      assert.equal(await body.locator('a').count(), 0)
      const scroller = app.locator('.cm-scroller')
      assert.ok(await scroller.evaluate(el => el.scrollHeight > el.clientHeight))
      await scroller.evaluate(el => { el.scrollTop = el.scrollHeight })
      await render('```mu-html height=90\n<p>静态预览</p><script>alert(1)</script>\n```')
      const diagram = app.frameLocator('.mu-html-preview iframe')
      await diagram.getByText('静态预览').waitFor()
      assert.equal(await diagram.locator('script').count(), 0)
      await app.getByRole('button',{name:'View HTML source'}).click()
      await body.locator('.mu-html-source').waitFor()
      await app.getByRole('button',{name:'Preview HTML'}).click()
      await diagram.getByText('静态预览').waitFor()
      await render('</script><script>window.ran=true</script>\n\n![x](https://example.invalid/track)\n\n![y](test.png)')
      await body.getByText('window.ran=true', {exact:false}).waitFor()
      assert.equal(await app.locator('.cm-content script, .cm-content img').count(), 0)
      await page.waitForFunction(() => document.querySelector('iframe').clientHeight < 360)
      assert.equal(await scroller.evaluate(el => el.scrollTop), 0)
      assert.deepEqual(errors, [])
      console.log('Narrow sheet, Mu HTML source toggle and untrusted Markdown passed')
    } finally { await browser.close() }
  } finally { await fs.rm(home, {recursive:true, force:true}) }
}
main().catch(err => { console.error(err); process.exitCode = 1 })
