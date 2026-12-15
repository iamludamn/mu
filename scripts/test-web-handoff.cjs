// Real standalone browser and separate MCP Apps iframes. The browser has
// its own Cloud sync login. Only the AppBridge host can receive ui/message.
const assert = require('node:assert/strict')
const path = require('node:path')

const button = (root, name) => root.getByRole('button', {name, exact:true})
const capture = async (target, name) => {
  if (process.env.MU_TRACE) await target.screenshot({path:path.join(process.env.MU_TRACE, name + '.png')})
}

async function connectBrowser(page, endpoint, token) {
  await page.goto(endpoint + '/app/')
  await button(page, 'Settings').click()
  await page.getByRole('menuitem', {name:'Cloud sync'}).click()
  const dialog = page.getByRole('dialog', {name:'Cloud sync'})
  await dialog.getByLabel('Server URL').fill(endpoint)
  await dialog.getByLabel('Bearer token').fill(token)
  await button(dialog, 'Connect').click()
  await button(dialog, 'Sync now').waitFor()
  await button(dialog, 'Close').click()
}

module.exports = async function checkWebHandoff({browser, endpoint, token, mount, tools, agent, client, call}) {
  const tool = tools.find(t => t.name === 'mu_web_link')
  assert.equal(tool.annotations.readOnlyHint, true)
  const next = async (name, args) => {
    const result = await agent.callTool({name, arguments:args})
    assert.ok(!result.isError, JSON.stringify(result.content))
    return result
  }
  const link = async (args, key, value) => {
    const result = await next('mu_web_link', args)
    const {url, revision, localOnly} = result.structuredContent
    const parsed = new URL(url)
    assert.equal(parsed.origin + parsed.pathname, endpoint + '/app/')
    assert.equal(parsed.username + parsed.password + parsed.search, '')
    const expected = [[key,value]]
    if (key === 'note') expected.push(['review','1'])
    assert.deepEqual([...new URLSearchParams(parsed.hash.slice(1))], expected)
    assert.equal(revision, args.revision)
    assert.equal(localOnly, true)
    assert.ok(!JSON.stringify(result).includes(token))
    assert.ok(!JSON.stringify(result).includes('私密正文'))
    return url
  }
  const name = '联调/路线 #1 + 书店&石桥.md'
  const content = '# 路线\r\n\r\n正式笔记的私密正文。\r\n\r\n🌧 走过 **石桥**。'
  const note = (await call('write_note', {path:name, content})).structuredContent
  const url = await link({path:name, revision:note.revision}, 'note', name)
  assert.equal((await call('read_note', {path:url})).structuredContent.content, content)
  const manifest = async () => (await call('list_notes', {})).structuredContent
  const initial = await manifest()
  const markdown = '# 沿河散步\r\n\r\n经过 **石桥**。\r\n\r\n🌧 回到 **石桥**，看倒影。\r\n\r\n聊天文档的私密正文。'
  const seed = await call('mu_edit', {markdown, display_mode:'fullscreen'})
  const {spaceId, revision} = seed.structuredContent
  const source = {space_id:spaceId, revision}
  const chatURL = await link(source, 'space', spaceId)
  const api = endpoint + '/v1/space?space_id=' + spaceId
  const auth = {Authorization:'Bearer ' + token}
  assert.equal((await fetch(api)).status, 401)
  assert.equal((await fetch(api, {headers:auth})).status, 412)
  const {workspace} = await (await fetch(endpoint + '/v1/notes', {headers:auth})).json()
  const headers = {...auth, 'Mu-Workspace':workspace}
  const read = async () => (await fetch(api, {headers})).json()
  const calls = [], cards = []
  const open = async result => {
    const card = await mount(result, request => {
      calls.push(request.name)
      return client.callTool(request)
    })
    cards.push(card.page)
    return card
  }
  const context = await browser.newContext({viewport:{width:425,height:750}})
  context.setDefaultTimeout(10000)
  const web = await context.newPage()
  const errors = []
  context.on('page', page => page.on('pageerror', e => errors.push(e.message)))
  web.on('pageerror', e => errors.push(e.message))
  context.on('request', req => {
    if (req.url().includes(token)) errors.push('credential in URL')
  })
  try {
    const response = await web.goto(chatURL)
    assert.equal(response.headers()['x-frame-options'], 'DENY')
    await web.getByRole('alert').filter({hasText:'Cloud sync'}).waitFor()
    assert.ok(!(await web.locator('body').innerText()).includes('私密正文'))
    const library = await context.newPage()
    await connectBrowser(library, endpoint, token)
    await library.goto(url.replace('&review=1',''))
    await library.getByLabel('Note body').getByText('正式笔记的私密正文。').waitFor()
    assert.equal(await library.locator('.mu-web-space').count(), 0)
    await library.close()
    await button(web, '重试').click()
    const reader = web.locator('.mu-web-space .cm-content[aria-readonly=true]')
    await reader.getByText('聊天文档的私密正文。').waitFor()
    assert.equal(await web.locator('[contenteditable=true]').count(), 0)
    await capture(web, 'web-space')
    console.log('Credential-free note and chat URLs, isolated browser login and workspace guard passed')

    const {page, app} = await open(seed)
    await app.locator('main[data-mode=fullscreen]').waitFor()
    const body = app.locator('.mu-space-editor .cm-content')
    const messages = () => page.evaluate(() => window.messages.length)
    const sent = async (page, count) => {
      await page.waitForFunction(n => window.messages.length === n && window.reply === window.messages.at(-1), count)
      const {role, content} = await page.evaluate(() => window.lastMessage)
      assert.equal(role, 'user')
      assert.equal(content.length, 1)
      assert.equal(content[0].type, 'text')
      assert.ok(!content[0].text.includes('私密正文'))
      return JSON.parse(content[0].text.split('\n').at(-1))
    }
    const annotate = async (root, editor, index, feedback) => {
      await editor.locator('.mu-md-strong').nth(index).selectText()
      await button(root, '批注').click()
      await root.getByRole('textbox', {name:'写下批注'}).fill(feedback)
    }
    const proposal = async (target, quote_start, replacement, summary) => {
      const result = await next('mu_propose', {...target, quote:'石桥', quote_start, replacement, summary})
      const review = await open(result)
      await review.app.locator('.mu-patch-lines').getByText(replacement, {exact:false}).first().waitFor()
      for (const label of ['接受','拒绝','请重改']) assert.ok(await button(review.app, label).isEnabled())
      assert.equal((await read()).markdown, markdown)
      return review
    }
    const immediate = '第二处请具体写成青石桥'
    await annotate(app, body, 1, immediate)
    await capture(page.locator('iframe'), 'fullscreen-comment')
    await button(app, '立即交给 Agent 改写').click()
    const single = await sent(page, 1)
    assert.deepEqual(single, {...source, quote:'石桥', quote_start:markdown.lastIndexOf('石桥') + 1, feedback:immediate})
    assert.deepEqual((await read()).events, [])
    const first = await proposal(source, single.quote_start, '青石桥', single.feedback)
    await capture(first.page.locator('iframe'), 'fullscreen-proposal')
    await button(first.app, '拒绝').click()
    await first.app.getByText('已拒绝，原文未改动').waitFor()
    assert.equal((await read()).revision, revision)
    console.log('Fullscreen paper plane delivered the exact second selection as a user message and a pending diff')

    const feedback = '第一处请写成木桥'
    await annotate(web, reader, 0, feedback)
    assert.equal(await web.locator('.mu-comment-send-now').count(), 0)
    await capture(web, 'web-annotation')
    const saved = web.waitForResponse(r => r.url() === endpoint + '/v1/space/comment' && r.request().method() === 'POST')
    await button(web, '保存批注').click()
    const {revision:updated, event} = await (await saved).json()
    assert.notEqual(updated, revision)
    assert.equal(event.quoteStart, markdown.indexOf('石桥') + 1)
    assert.equal(event.body, feedback)
    await web.getByRole('status').filter({hasText:'批注已保存'}).waitFor()
    const stale = await agent.callTool({name:'mu_web_link', arguments:source})
    assert.equal(stale.isError, true)
    const conflict = await fetch(endpoint + '/v1/space/comment', {
      method:'POST', headers:{...headers,'Content-Type':'application/json'},
      body:JSON.stringify({spaceId, revision, quote:'石桥', quoteStart:event.quoteStart, body:'过时意见'}),
    })
    assert.equal(conflict.status, 412)
    const send = button(app, '发送给 Agent（1）')
    await send.waitFor({timeout:12000})
    assert.equal(await messages(), 1)
    assert.equal(await app.locator('.mu-space-state').innerText(), '')
    await capture(page.locator('iframe'), 'fullscreen-web-comment')
    await send.click()
    const shared = await sent(page, 2)
    assert.deepEqual(shared, {space_id:spaceId, revision:updated, comments:[{id:event.id, version:event.version || 0}]})
    const turn = (await next('mu_edit', shared)).structuredContent
    assert.equal(turn.events.length, 1)
    assert.equal(turn.events[0].body, feedback)
    const review = await proposal(shared, turn.events[0].quoteStart, '木桥', turn.events[0].body)
    assert.ok(!calls.includes('mu_apply_proposal'))
    await button(review.app, '接受').click()
    await review.app.getByText(/已接受并更新临时文档/).waitFor()
    const changed = markdown.replace('石桥','木桥')
    const final = await read()
    assert.equal(final.markdown, changed)
    assert.ok(final.events.find(e => e.id === event.id).addressed)
    await reader.getByText('木桥').first().waitFor({timeout:12000})
    await body.getByText('木桥').first().waitFor({timeout:12000})
    await capture(web, 'web-confirmed')
    assert.deepEqual(calls.filter(n => n !== 'mu_space_read'), ['mu_apply_proposal'])
    assert.deepEqual(await manifest(), initial)
    console.log('Web comment reached the original fullscreen card, explicit send, cross-turn review and accepted revision passed')

    // A note review uses the server timeline. Its revision only covers the
    // body. Adding a comment must refresh the card without changing the text.
    const expanded = await open(await call('preview_note', {path:url, display_mode:'fullscreen'}))
    await expanded.app.locator('main[data-mode=fullscreen] .mu-document .cm-content[contenteditable=true]').waitFor()
    await web.goto(url)
    await reader.getByText('正式笔记的私密正文。').waitFor()
    await capture(web, 'web-note')
    const request = '写明桥的名字'
    await annotate(web, reader, 0, request)
    const posted = web.waitForResponse(r => r.url() === endpoint + '/v1/space/comment' && r.request().method() === 'POST')
    await button(web, '保存批注').click()
    const result = await (await posted).json()
    assert.equal(result.revision, note.revision)
    const queued = button(expanded.app, '将 1 条批注交给 Agent')
    await queued.waitFor({timeout:12000})
    assert.equal(await expanded.page.evaluate(() => window.messages.length), 0)
    await capture(expanded.page.locator('iframe'), 'fullscreen-note-queue')
    await queued.click()
    const batch = await sent(expanded.page, 1)
    const ref = {id:result.event.id, version:result.event.version || 0}
    const quote_start = content.indexOf('石桥') + 1
    assert.deepEqual(batch, {path:name, revision:note.revision, comments:[{...ref, quote:'石桥', quote_start, body:request}]})
    const proposed = await next('propose_edit', {
      path:batch.path, revision:batch.revision, comments:[ref], quote:'石桥', quote_start, replacement:'月湖桥', summary:request,
    })
    const card = await open(proposed)
    await button(card.app, '接受').waitFor()
    assert.deepEqual(await manifest(), initial)
    // Two readers have the same version. Only the idle editor can refresh
    // when a proposal is accepted in another card.
    const editing = await open(await call('preview_note', {path:name, display_mode:'fullscreen'}))
    const local = editing.app.locator('.mu-document .cm-content[contenteditable=true]')
    await local.getByText('石桥').first().click()
    await editing.page.keyboard.press('End')
    await editing.page.keyboard.insertText('本地补充')
    await editing.app.getByText('未保存', {exact:true}).waitFor()
    const before = await local.innerText()
    assert.match(before, /本地补充/)
    await button(card.app, '接受').click()
    await card.app.getByText('已接受并写入笔记，已结算关联批注').waitFor()
    await reader.getByText('月湖桥').first().waitFor({timeout:12000})
    await expanded.app.locator('.mu-document .cm-content').getByText('月湖桥').first().waitFor({timeout:12000})
    assert.equal(await local.innerText(), before)
    assert.ok(await button(editing.app, '保存').isEnabled())
    assert.ok(!calls.includes('mu_save'))
    assert.equal((await next('read_note', {path:url})).structuredContent.content, content.replace('石桥','月湖桥'))
    assert.equal((await read()).markdown, changed)
    assert.deepEqual(errors, [])
    console.log('Ordinary note editor, linked note review, fullscreen handoff and isolated note acceptance passed')
  } catch (error) {
    await capture(web, 'web-handoff-failure')
    for (const [index, card] of cards.entries()) await capture(card, 'web-host-failure-' + index)
    throw error
  } finally {
    await context.close()
    await Promise.all(cards.map(card => card.close()))
  }
}
