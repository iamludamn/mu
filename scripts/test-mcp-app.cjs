// After build-web.py and go build -o bin/mdnote ./cmd/app, run with the
// same NODE_PATH and Chromium executable as test-web-sync.cjs.
const assert = require('node:assert/strict')
const fs = require('node:fs/promises')
const os = require('node:os')
const net = require('node:net')
const {once} = require('node:events')
const {spawn, execFileSync} = require('node:child_process')
const path = require('node:path')
const {createRequire} = require('node:module')
const {chromium} = require('playwright-core')
const editor = path.resolve(__dirname, '../internal/webeditor')
const fromEditor = createRequire(path.join(editor, 'package.json'))
const {Client} = fromEditor('@modelcontextprotocol/client')
const {StdioClientTransport} = fromEditor('@modelcontextprotocol/client/stdio')
const esbuild = fromEditor('esbuild')

async function connect(home, client, server) {
  const config = path.join(home, process.platform === 'darwin' ? 'Library/Application Support' : '.config', 'Mu')
  await fs.mkdir(config, {recursive:true})
  await fs.writeFile(path.join(config, 'sync.json'), JSON.stringify({directory:path.join(home,'notes'), server}))
  await fs.writeFile(path.join(config, 'sync.token'), 'offline-test', {mode:0o600})
  await client.connect(new StdioClientTransport({
    command:process.argv[3] || path.resolve(__dirname, '../bin/mdnote'), args:['-mcp'],
    env:{HOME:home, XDG_CONFIG_HOME:path.join(home, '.config')},
  }))
}

async function preview(home, markdown) {
  const client = new Client({name:'mu-test', version:'1'}, {capabilities:{extensions:{
    'io.modelcontextprotocol/ui':{mimeTypes:['text/html;profile=mcp-app']},
  }}})
  try {
    await connect(home, client, 'https://offline.invalid')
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

// Two separate surfaces. Use a real web workspace on the same temporary
// sync target, without giving either iframe the other surface's URL.
async function checkReader(home, page, app, name, original, button) {
  const folder = path.join(home, 'notes')
  await fs.mkdir(path.dirname(path.join(folder, name)), {recursive:true})
  await fs.writeFile(path.join(folder, name), original)
  const reader = await page.context().browser().newPage()
  const helper = spawn(process.argv[3] || path.resolve(__dirname, '../bin/mdnote'), ['-web','-dir',folder],
    {env:{HOME:home, XDG_CONFIG_HOME:path.join(home, '.config')}, stdio:['ignore','pipe','pipe']})
  try {
    const [url] = await Promise.race([once(helper.stdout,'data'), once(helper,'exit').then(() => {throw Error('workspace stopped')})])
    const waiting = reader.waitForRequest(r => r.method() === 'POST' && r.postDataJSON()?.Op === 'workspace.reveal', {timeout:8000})
    await reader.goto(url.toString().trim() + '#note=' + encodeURIComponent(name))
    await waiting
    const editor = reader.locator('.mu-sheet .cm-content')
    await editor.waitFor()
    const position = () => editor.evaluate(el => el.ownerDocument.getSelection().anchorOffset)
    const start = await position()
    await button('定位原文').click()
    await reader.locator('.mu-comment-located').first().waitFor({timeout:4000})
    await app.getByText('已定位',{exact:true}).waitFor()
    assert.equal(await position(), start)
    assert.equal(await page.evaluate(() => window.mode),'inline')
    if (process.env.MU_TRACE) await reader.screenshot({path:path.join(process.env.MU_TRACE,'web.png')})
    console.log('Web reader located the citation without changing selection or expanding chat')
  } finally {
    await reader.close()
    helper.kill()
  }
}

// Start a real, temporary sync target. The UI can write only through the
// AppBridge proxy below, which records every request before forwarding it.
async function checkReview(home, page, app, original) {
  const server = path.join(home, 'mu-server')
  execFileSync('go', ['build', '-o', server, './cmd/mu-server'], {cwd:path.resolve(editor, '../..')})
  const reservation = net.createServer()
  reservation.listen(0, '127.0.0.1')
  await once(reservation, 'listening')
  const addr = '127.0.0.1:' + reservation.address().port
  await new Promise(resolve => reservation.close(resolve))
  const host = spawn(server, ['-listen', addr, '-db', path.join(home, 'test.db')], {
    env:{HOME:home, MU_SYNC_TOKEN:'offline-test'}, stdio:['ignore','ignore','pipe'],
  })
  const client = new Client({name:'mu-test',version:'1'}, {capabilities:{}})
  try {
    await once(host.stderr, 'data')
    const endpoint = 'http://' + addr
    await connect(home, client, endpoint)
    const name = '随笔/雨后散步.md'
    const link = endpoint + '/app/#note=' + name
    const call = async (name, args) => {
      const result = await client.callTool({name, arguments:args})
      assert.ok(!result.isError, JSON.stringify(result.content))
      return result
    }
    const writes = [], manual = []
    const tools = (await client.listTools()).tools
    for (const name of ['mu_activity','mu_comment','mu_save','mu_accept_edit','mu_reveal_quote']) {
      assert.deepEqual(tools.find(t => t.name === name)._meta.ui.visibility, ['app'])
    }
    await page.exposeFunction('callMu', async request => {
      if (request.name === 'mu_save') manual.push(request.arguments)
      if (['read_note', 'mu_reveal_quote', 'mu_activity', 'mu_comment', 'mu_save'].includes(request.name)) return client.callTool(request)
      assert.ok(['write_note','mu_accept_edit'].includes(request.name))
      writes.push(request.arguments)
      return client.callTool(request)
    })
    const read = async () => (await call('read_note', {path:name})).structuredContent
    const send = result => page.evaluate(r => window.bridge.sendToolResult(r), result)
    const button = name => app.getByRole('button', {name, exact:true})
    const {revision} = (await call('write_note', {path:name, content:original})).structuredContent
    const quote = original.split('\n\n')[1]
    await page.setViewportSize({width:710,height:760})
    const excerpt = await call('preview_note', {path:link, quote, revision})
    assert.equal(excerpt.structuredContent.markdown, quote)
    await send(excerpt)
    await app.getByText('原文摘录').waitFor()
    assert.equal(await app.locator('.mu-md-h1').count(), 0)
    await app.getByText(name).waitFor()
    await checkReader(home, page, app, name, original, button)
    await page.setViewportSize({width:1030,height:760})
    await button('展开').click()
    await app.locator('.mu-md-h1:visible').waitFor()
    assert.equal(await page.evaluate(() => window.mode), 'fullscreen')
    await app.locator('.mu-selected-text').first().waitFor()
    const editorBody = app.locator('.mu-document .cm-content[contenteditable=true]')
    const trace = process.env.MU_TRACE
    await button('提问').click()
    await page.waitForFunction(() => window.reply.includes('屋檐'))
    assert.ok(!(await page.evaluate(() => window.reply)).includes('石桥'))
    await button('改写').click()
    await app.getByLabel('改写要求').fill('加一个地标')
    await button('发送').click()
    await page.waitForFunction(() => window.reply.includes('加一个地标'))
    const request = JSON.parse((await page.evaluate(() => window.reply)).split('\n')[1])
    assert.deepEqual(request,{path:name,revision,quote,quote_start:original.indexOf(quote)+1,feedback:'加一个地标'})
    assert.deepEqual(writes,[])
    await button('大纲').click()
    await button('沿途停三次').click()
    if (trace) await page.locator('iframe').screenshot({path:path.join(trace,'expanded.png')})
    await button('大纲').click()
    await editorBody.locator('.mu-md-strong').first().selectText()
    await button('评论').click()
    const comment = app.getByRole('textbox', {name:'写下评论'})
    await comment.fill('这里补充地名。')
    await button('发送').click()
    await comment.waitFor({state:'hidden'})
    await button('事件流').click()
    await app.getByText('这里补充地名。').waitFor()
    const activity = async () => (await call('mu_activity',{path:name})).structuredContent.events
    const [change, feedback] = await activity()
    assert.equal(change.kind, 'update')
    assert.equal(feedback.author, 'user')
    assert.ok(feedback.quote.includes('梧桐树下'))
    assert.ok(!feedback.read)
    await page.waitForFunction(id => window.decision?.comment?.id === id, feedback.id)
    await button('编辑').click()
    const edit = app.getByRole('textbox', {name:'编辑评论'})
    await edit.fill('补充书店附近的地名。')
    await edit.press('Control+Enter')
    await app.getByText('补充书店附近的地名。').waitFor()
    assert.equal((await activity())[1].version, 1)
    if (trace) await page.locator('iframe').screenshot({path:path.join(trace,'comment.png')})
    await app.locator('.mu-timeline button:has(time)').click()
    await app.locator('.mu-document .mu-change-review').waitFor()
    await button('关闭').click()
    await button('事件流').click()
    assert.ok(!(await activity())[1].read)
    assert.deepEqual(manual, [])
    console.log('Full note, selection, outline, reader comment and non-consuming history passed')
    await button('收起').click()
    await app.getByText('原文摘录').waitFor()
    assert.equal(await app.locator('.mu-md-h1:visible').count(), 0)

    const updated = original.replace(quote, '雨刚停，**梧桐叶** 还在滴水。顺着河岸往前走，第二座石桥旁就是旧书店。')
      .replace('不必走得太远，换条路回家就好。', '回家时走另一条路，看看雨把哪家门前的花打落了。')
    const proposal = await call('propose_edit', {path:link, revision, content:updated, summary:'补上书店的位置，改写结尾'})
    await page.setViewportSize({width:710,height:760})
    await send(proposal)
    await button('确认写入').waitFor()
    assert.equal(await app.locator('.mu-changes .before').count(), 2)
    await app.locator('.mu-changes .after').first().getByText('第二座石桥', {exact:false}).waitFor()
    if (trace) {
      await fs.writeFile(path.join(trace,'proposal.json'), JSON.stringify(proposal))
      await fs.writeFile(path.join(trace,'excerpt.json'), JSON.stringify(excerpt))
      await page.locator('iframe').screenshot({path:path.join(trace,'review.png')})
    }
    await button('展开').click()
    await app.locator('main[data-mode=fullscreen] .mu-change-review').waitFor()
    await button('收起').click()
    await button('下一处').click()
    await app.getByText('2 / 2').waitFor()
    await button('源码').click()
    await app.locator('pre').filter({hasText:'**梧桐叶**'}).waitFor()
    await button('排版').click()
    await button('取消').click()
    await page.waitForFunction(() => window.decision?.decision === 'cancelled')
    assert.deepEqual(writes, [])
    assert.deepEqual(await read(), {revision, content:original})
    await send(proposal)
    await button('确认写入').evaluate(el => { el.click(); el.click() })
    await app.getByText('已写入笔记').waitFor()
    await page.waitForFunction(() => window.decision?.decision === 'saved')
    assert.equal(writes.length, 1)
    const saved = await read()
    assert.equal(saved.content, updated)
    assert.equal(await page.evaluate(() => window.decision.newRevision), saved.revision)
    assert.equal(writes[0].revision, revision)
    assert.equal(writes[0].path, name)
    const next = await call('propose_edit', {path:name, revision:saved.revision, quote:'旧书店。', replacement:'小书店。', summary:'调整名称'})
    await send(next)
    await button('接受').waitFor()
    await call('write_note', {path:name, revision:saved.revision, content:'并行编辑'})
    await button('接受').click()
    await app.getByText('原文已更新，请重新生成提案').waitFor()
    assert.equal((await read()).content, '并行编辑')
    assert.equal(writes.length, 2)
    console.log('MCP excerpt, review navigation, cancellation, guarded write and conflict passed')


    // Each result can be mounted as its own chat turn. No draft or decision
    // depends on having a previous card in this iframe.
    const example = '随笔/散步路线.md'
    const first = '沿着河岸走到旧书店，听屋檐的水一滴滴落下来。'
    const second = '不必走得太远，换条路回家就好。'
    const start = (await call('write_note',{path:example,content:original})).structuredContent
    const input = {path:example, revision:start.revision}
    const revisedFirst = '沿河走，过了石桥就是旧书店。站在檐下，听雨水一滴滴落下来。'
    const revisedSecond = '回家时换条路，看看雨后的城。'
    const block1 = await call('propose_edit',{...input,quote:first,replacement:revisedFirst,summary:'补上石桥这个地标'})
    const block2 = await call('propose_edit',{...input,quote:second,replacement:revisedSecond,summary:'把结尾写得更轻一点'})
    const citation = await call('preview_note',{...input, quote})
    const readExample = () => call('read_note',{path:example})
    const sourceNote = await readExample()
    assert.equal(block1.structuredContent.before, first)
    assert.equal(block2.structuredContent.after, revisedSecond)
    if (trace) for (const [key,result] of Object.entries({block1,block2,citation,source:sourceNote})) {
      await fs.writeFile(path.join(trace,key+'.json'), JSON.stringify(result))
    }
    await send(await call('preview_note',{...input, quote, display_mode:'fullscreen'}))
    await app.locator('main[data-mode=fullscreen] .mu-document .mu-selected-text').first().waitFor()
    await button('收起').click()
    await send(citation)
    await button('定位原文').click()
    await app.locator('.mu-document .mu-selected-text').first().waitFor()
    assert.equal(await page.evaluate(() => window.mode), 'fullscreen')
    await button('收起').click()
    await page.setViewportSize({width:360,height:760})
    await send(block1)
    await button('接受').waitFor()
    assert.equal(await app.locator('.mu-patch').evaluate(el => el.scrollWidth <= el.clientWidth), true)
    await button('请重改').click()
    await app.getByLabel('修改意见').fill('不换行')
    await button('发送').click()
    await page.waitForFunction(() => window.reply.includes('不换行'))
    await app.getByText('已请助手重改，原文未改动').waitFor()
    await send(block2)
    await button('拒绝').click()
    await app.getByText('已拒绝，原文未改动').waitFor()
    assert.equal((await readExample()).structuredContent.content, original)
    await page.setViewportSize({width:710,height:760})
    for (const [i,block] of [block2,block1].entries()) {
      await send(block)
      await button('接受').waitFor()
      await button('展开').click()
      await app.locator('.mu-document .mu-selected-text').first().waitFor()
      await button('收起').click()
      if (trace) await page.locator('iframe').screenshot({path:path.join(trace,'block'+(2-i)+'.png')})
      await button('接受').evaluate(el => {el.click(); el.click()})
      await app.getByText('已接受并写入笔记').waitFor()
      const expected = original.replace(second, revisedSecond)
      assert.equal((await readExample()).structuredContent.content, i ? expected.replace(first,revisedFirst) : expected)
      assert.equal(writes.length, 3+i)
    }
    // A host without tools or messages must never imply it can save.
    await page.evaluate(async result => {
      const f = document.createElement('iframe')
      f.id = 'readonly'
      f.sandbox = 'allow-scripts'
      f.srcdoc = document.querySelector('iframe').srcdoc
      document.body.append(f)
      const bridge = new MCP.AppBridge(null,{name:'reader',version:'1'},{},{hostContext:{displayMode:'inline',availableDisplayModes:['inline']}})
      bridge.oninitialized = () => bridge.sendToolResult(result)
      await bridge.connect(new MCP.PostMessageTransport(f.contentWindow,f.contentWindow))
    }, block1)
    const restricted = page.frameLocator('#readonly')
    await restricted.getByText('仅供审阅 · 当前对话无法写入').waitFor()
    assert.equal(await restricted.locator('.mu-patch button').count(), 0)
    await page.evaluate(() => document.querySelector('#readonly').remove())
    console.log('Independent chat diffs, revision mapping, rework, reject, double click, fullscreen and excerpt fallback passed')

    const base = (await call('write_note', {path:name, revision:(await read()).revision, content:original})).structuredContent
    await send(await call('preview_note',{path:name,quote}))
    await button('展开').click()
    await editorBody.waitFor()
    await editorBody.locator('.mu-md-strong').first().selectText()
    await page.keyboard.insertText('桂花树下')
    await app.getByText('未保存',{exact:true}).waitFor()
    await button('收起').click()
    await app.getByText('展开继续 · 未保存').waitFor()
    assert.equal((await read()).content, original)
    await button('展开').click()
    await button('保存').click()
    await app.getByText('已同步').waitFor()
    const edited = await read()
    assert.equal(edited.content, original.replace('梧桐树下','桂花树下'))
    assert.equal(manual[0].revision, base.revision)
    assert.equal(manual.length, 1)
    await page.waitForFunction(rev => window.decision?.revision === rev, edited.revision)
    assert.equal((await activity()).length, 5) // 4 Agent updates + 1 comment
    await editorBody.locator('.mu-md-strong').first().selectText()
    await page.keyboard.insertText('柳树下')
    await call('write_note', {path:name, revision:edited.revision, content:'另一份改动'})
    await button('保存').click()
    await app.getByText('原文已更新。',{exact:false}).waitFor()
    await app.locator('.mu-document .mu-change-review').getByText('柳树下',{exact:false}).first().waitFor()
    assert.equal((await read()).content, '另一份改动')
    await button('另存为').click()
    await app.getByRole('textbox', {name:'新笔记路径'}).fill('我的草稿')
    await button('新建笔记').click()
    await app.locator('.mu-note-nav').getByText('我的草稿.md').waitFor()
    assert.equal((await call('read_note',{path:'我的草稿.md'})).structuredContent.content, original.replace('梧桐树下','柳树下'))
    assert.equal((await read()).content, '另一份改动')
    await button('收起').click()
    console.log('Manual save, retained draft, model context and conflict copy passed')

    const longPath = '长文.md', target = '第二次看见桥。'
    const prefix = '# 散步笔记 🌧\r\n\r\n' + (target + '\r\n\r\n').repeat(180)
    const content = prefix + target + '\r\n\r\n' + '继续散步。\r\n\r\n'.repeat(80)
    await call('write_note',{path:longPath, content})
    const long = await call('preview_note',{path:longPath, quote:target, quote_start:prefix.length + 1})
    await send(long)
    await app.getByText(longPath).waitFor()
    await page.setViewportSize({width:354,height:760})
    await button('展开').click()
    await app.locator('.mu-document .mu-selected-text').first().waitFor()
    const scroll = app.locator('.mu-document .cm-scroller')
    assert.ok(await scroll.evaluate(el => el.scrollTop > 3000))
    await button('提问').click()
    await page.waitForFunction(offset => window.reply.includes('"quoteStart":' + offset), prefix.length + 1)
    await scroll.evaluate(el => { el.scrollTop = 1800 })
    const top = await scroll.evaluate(el => el.scrollTop)
    await button('收起').click()
    await button('展开').click()
    await editorBody.waitFor()
    assert.ok(Math.abs(await scroll.evaluate(el => el.scrollTop) - top) < 50)
    assert.ok(await app.locator('.mu-note-nav').evaluate(el => el.scrollWidth <= el.clientWidth))
    await button('收起').click()
    await call('mu_save',{path:longPath, revision:long.structuredContent.revision, content:target + target})
    await send(long)
    await button('展开').click()
    await app.getByText('原文已更新，无法唯一定位摘录。').waitFor()
    assert.equal(await app.locator('.mu-document .mu-selected-text').count(),0)
    await button('收起').click()
    console.log('Long CRLF note, repeated anchor, preserved scroll, stale excerpt and narrow controls passed')

    const htmlPath = '图示.md', block = '```mu-html height=90\r\n<p>沿河路线</p>\r\n```'
    const source = '# 散步 🌦\r\n\r\n' + block
    await call('mu_save',{path:htmlPath,content:source})
    await send(await call('preview_note',{path:htmlPath}))
    await app.getByText(htmlPath).waitFor()
    await button('展开').click()
    await button('评论整个 HTML 块').click()
    await comment.fill('改为逆时针。')
    await comment.press('Control+Enter')
    await comment.waitFor({state:'hidden'})
    const [event] = (await call('mu_activity',{path:htmlPath})).structuredContent.events
    assert.equal(event.quote, block)
    assert.equal(event.quoteStart, source.indexOf(block)+1)
    await button('收起').click()
    console.log('Whole HTML block comment with original line endings passed')
  } finally {
    await client.close()
    if (host.exitCode === null) { host.kill(); await once(host, 'exit') }
  }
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
        const bridge = new MCP.AppBridge(null, {name:'mu-test',version:'1'}, {message:{text:{}}, serverTools:{}, updateModelContext:{text:{}}}, {hostContext:{theme:'light',displayMode:'inline',availableDisplayModes:['inline','fullscreen','pip']}})
        window.mode = 'inline'
        window.setMode = mode => {
          window.mode = mode
          frame.style.height = mode === 'fullscreen' ? '740px' : window.cardHeight + 'px'
          bridge.setHostContext({displayMode:mode})
          return {mode}
        }
        bridge.onrequestdisplaymode = async ({mode}) => window.deny ? {mode:'inline'} : window.setMode(mode)
        bridge.onsizechange = ({height}) => {
          if (window.mode === 'fullscreen') return
          window.cardHeight = height
          frame.style.height = height + 'px'
        }
        bridge.onmessage = async ({content}) => {window.reply = content[0].text; return {}}
        bridge.oncalltool = request => window.callMu(request)
        bridge.onupdatemodelcontext = async ({content}) => { window.decision = JSON.parse(content[0].text); return {} }
        bridge.oninitialized = async () => {
          await bridge.sendToolInput({arguments:{markdown:result.structuredContent.markdown}})
          await bridge.sendToolResult(result)
        }
        await bridge.connect(new MCP.PostMessageTransport(frame.contentWindow, frame.contentWindow))
        window.bridge = bridge
        frame.srcdoc = resource
      }, {resource, result})
      const app = page.frameLocator('iframe')
      const body = app.locator('.mu-workspace > .mu-sheet > .mu-editor-parent:not([hidden]) .cm-content')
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
      const mode = m => app.locator('main[data-mode=' + m + ']').waitFor()
      const action = name => app.getByRole('button', {name,exact:true}).click()
      await action('展开')
      await mode('fullscreen')
      await page.evaluate(() => window.setMode('inline'))
      await mode('inline')
      await action('画中画')
      await mode('pip')
      await action('返回对话')
      await mode('inline')
      await page.evaluate(() => { window.deny = true })
      await action('展开')
      await mode('expanded')
      await action('收起')
      await mode('inline')
      await page.evaluate(() => {
        window.deny = false
        window.bridge.setHostContext({availableDisplayModes:['inline']})
      })
      await app.getByRole('button', {name:'画中画'}).waitFor({state:'hidden'})
      await action('展开')
      await mode('expanded')
      assert.equal(await page.evaluate(() => window.mode), 'inline')
      await action('收起')
      await page.evaluate(() => window.bridge.setHostContext({availableDisplayModes:['inline','fullscreen']}))
      console.log('Fullscreen, host collapse, picture-in-picture and denied fullscreen fallback passed')
      await page.setViewportSize({width:340,height:760})
      await page.evaluate(() => window.bridge.setHostContext({theme:'dark'}))
      await app.locator('html[data-theme=dark] .mu-table-head:visible').waitFor()
      await page.evaluate(() => window.bridge.setHostContext({theme:'light'}))
      await app.locator('html[data-theme=light]').waitFor()
      assert.ok(await app.locator('body').evaluate(el => el.scrollWidth <= el.clientWidth))
      const render = markdown => page.evaluate(markdown => window.bridge.sendToolResult({
        structuredContent:{markdown}, content:[{type:'text',text:markdown}],
      }), markdown)
      await render('- [ ] [散步](https://example.invalid/)\n\n' + '沿着河岸走。\n\n'.repeat(200))
      assert.ok(await body.locator('.mu-md-task').isDisabled())
      assert.equal(await body.locator('.mu-link-target').innerText(), '散步')
      assert.equal(await body.locator('a').count(), 0)
      const scroller = app.locator('.cm-scroller:visible')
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
      await action('展开')
      await app.locator('.mu-document .cm-content[contenteditable=true]').waitFor()
      assert.equal(await app.locator('.mu-document img,.mu-document script,.mu-document a').count(), 0)
      await action('收起')
      assert.equal(await app.locator('.cm-content script, .cm-content img').count(), 0)
      await page.waitForFunction(() => document.querySelector('iframe').clientHeight < 360)
      assert.equal(await scroller.evaluate(el => el.scrollTop), 0)
      console.log('Narrow sheet, Mu HTML source toggle and untrusted Markdown passed')
      try { await checkReview(home, page, app, markdown) }
      catch (error) {
        if (trace) await page.screenshot({path:path.join(trace,'failure.png')})
        console.error(errors)
        throw error
      }
      assert.deepEqual(errors, [])
    } finally { await browser.close() }
  } finally { await fs.rm(home, {recursive:true, force:true}) }
}
main().catch(err => { console.error(err); process.exitCode = 1 })
