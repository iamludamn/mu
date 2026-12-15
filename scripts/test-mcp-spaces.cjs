// Invoked by test-mcp-app.cjs against its real Go server, stdio helpers
// and sandboxed AppBridge. No direct access to the card's JS state.
const assert = require('node:assert/strict')
const path = require('node:path')

module.exports = async function checkSpaces({mount, tools, agent, client, call}) {
  const uri = tools.find(t => t.name === 'preview_note')._meta.ui.resourceUri
  for (const name of ['mu_view', 'mu_edit', 'mu_propose', 'mu_select', 'propose_edit']) {
    assert.equal(tools.find(t => t.name === name)._meta.ui.resourceUri, uri)
  }
  const internal = ['mu_space_read', 'mu_space_save', 'mu_space_comment', 'mu_space_publish',
    'mu_apply_proposal', 'mu_confirm_selection']
  for (const name of internal) assert.deepEqual(tools.find(t => t.name === name)._meta.ui.visibility, ['app'])

  const requests = [], cards = []
  const forwarded = name => requests.filter(r => r.name === name)
  const forward = request => {
    requests.push(request)
    assert.ok(internal.includes(request.name), request.name)
    return client.callTool(request)
  }
  const open = async (result, ...options) => {
    const {page, app} = await mount(result, forward, ...options)
    cards.push(page)
    await app.locator('main[data-intent=' + result.structuredContent.intent + ']').waitFor()
    const button = name => app.getByRole('button', {name, exact:true})
    const replay = () => page.evaluate(r => window.bridge.sendToolResult(r), result)
    const mode = value => app.locator('main[data-mode=' + value + ']').waitFor()
    const capture = async name => {
      await page.setViewportSize({width:354, height:760})
      await page.evaluate(() => window.bridge.setHostContext({theme:'dark'}))
      await app.locator('html[data-theme=dark]').waitFor()
      assert.ok(await app.locator('.mu-sheet').evaluate(el => el.scrollWidth <= el.clientWidth), name)
      if (process.env.MU_TRACE) await page.locator('iframe').screenshot({path:path.join(process.env.MU_TRACE, name+'.png')})
    }
    return {page, app, button, replay, mode, capture}
  }
  const nextTurn = async (name, args) => {
    const result = await agent.callTool({name, arguments:args})
    assert.ok(!result.isError, JSON.stringify(result.content))
    return result
  }
  const rejected = async (name, args) => {
    const result = await agent.callTool({name, arguments:args})
    assert.equal(result.isError, true, name)
  }
  const notes = async () => (await call('list_notes', {})).structuredContent
  const initial = await notes()
  try {
    const markdown = '# 周末散步\n\n从 **石桥** 出发。\n\n未公开的附录'
    const seed = await call('mu_edit', {markdown, display_mode:'fullscreen'})
    const {spaceId, revision} = seed.structuredContent
    assert.ok(spaceId && revision)
    const edit = await open(seed)
    await edit.mode('fullscreen')
    const body = edit.app.locator('.mu-space-editor .cm-content[contenteditable=true]')
    await body.locator('.mu-md-strong').selectText()
    await edit.page.keyboard.insertText('木桥')
    await edit.button('收起').click()
    await edit.mode('inline')
    await edit.replay()
    await edit.capture('space-edit')
    await body.getByText('木桥', {exact:false}).first().waitFor()
    assert.equal(forwarded('mu_space_save').length, 0, 'typing, blur and collapse must not trigger approval')
    await edit.button('同步草稿').click()
    await edit.button('同步草稿').waitFor({state:'hidden'})
    assert.equal(forwarded('mu_space_save').length, 1)
    await edit.button('交给 Agent').click()
    await edit.page.waitForFunction(() => window.messages.length === 1)
    const reply = await edit.page.evaluate(() => window.messages[0])
    assert.ok(!reply.includes('未公开的附录'))
    const shared = JSON.parse(reply.split('\n').at(-1))
    assert.equal(shared.space_id, spaceId)
    assert.notEqual(shared.revision, revision)
    const fresh = (await nextTurn('mu_edit', shared)).structuredContent
    assert.equal(fresh.markdown, markdown.replace('石桥','木桥'))
    assert.equal(fresh.revision, shared.revision)
    await rejected('mu_space_save', {spaceId, revision, markdown:'过时的编辑'})
    await rejected('mu_space_publish', {spaceId, revision:fresh.revision, path:'未确认.md', confirmed:false})
    assert.deepEqual(await notes(), initial)
    console.log('Independent stdio turn read the edited draft, stale and unconfirmed writes rejected')

    const context = {space_id:spaceId, revision:fresh.revision, quote:'木桥'}
    const excerpt = await nextTurn('mu_view', {...context,display_mode:'pip'})
    assert.equal(excerpt.structuredContent.markdown, '木桥')
    assert.ok(!JSON.stringify(excerpt).includes('未公开的附录'))
    const view = await open(excerpt)
    await view.mode('pip')
    await view.button('返回对话').click()
    await view.mode('inline')
    await view.capture('space-view')
    await view.button('展开').click()
    await view.mode('fullscreen')
    await view.app.getByText('未公开的附录', {exact:false}).first().waitFor()
    assert.equal(await view.app.locator('[contenteditable=true]').count(), 0)
    await view.page.close()

    const proposal = await nextTurn('mu_propose', {...context, summary:'换一处起点', replacement:'老街'})
    const {proposalId} = proposal.structuredContent
    await rejected('mu_apply_proposal', {proposalId, confirmed:false})
    const alternative = await nextTurn('mu_propose', {
      ...context, quote:'周末散步', summary:'改标题', replacement:'周末旅行',
    })
    const decline = await open(alternative)
    await decline.button('拒绝').click()
    await decline.app.getByText('已拒绝，原文未改动').waitFor()
    await decline.replay()
    await decline.app.getByText('已拒绝，原文未改动').waitFor()
    await decline.page.close()
    const review = await open(proposal)
    await review.capture('space-review')
    await review.button('请重改').click()
    const feedback = review.app.getByRole('textbox',{name:'修改意见'})
    await feedback.fill('改成江边')
    await review.button('展开').click()
    await review.mode('fullscreen')
    await review.button('收起').click()
    assert.equal(await feedback.inputValue(), '改成江边')
    await feedback.press('Escape')
    assert.equal(forwarded('mu_apply_proposal').length, 0)
    await review.button('接受').evaluate(el => { el.click(); el.click() })
    await review.app.getByText('已接受并更新临时文档').waitFor()
    await review.replay()
    await rejected('mu_apply_proposal', {proposalId, confirmed:true})
    assert.equal(forwarded('mu_apply_proposal').length, 1)
    const latest = (await nextTurn('mu_edit', {space_id:spaceId})).structuredContent
    assert.equal(latest.markdown, fresh.markdown.replace('木桥','老街'))
    await body.getByText('老街', {exact:false}).first().waitFor({timeout:12000})
    assert.deepEqual(await notes(), initial)
    await review.page.close()
    console.log('Read-only excerpt, retained feedback, single confirmed change and live editor refresh passed')

    const saved = '散步定稿.md'
    await edit.button('保存到 Mu').click()
    await edit.app.getByRole('textbox', {name:'新笔记路径'}).fill('散步定稿')
    assert.equal(forwarded('mu_space_publish').length, 0)
    await edit.button('新建笔记').click()
    await edit.app.getByText(saved, {exact:false}).first().waitFor()
    assert.equal(forwarded('mu_space_publish').length, 1)
    const read = async () => (await nextTurn('read_note', {path:saved})).structuredContent
    assert.equal((await read()).content, latest.markdown)
    await rejected('mu_space_publish', {spaceId, revision:latest.revision, path:saved, confirmed:true})

    const choices = await nextTurn('mu_select', {
      prompt:'安排参考顺序', multiple:true, require_target:true, options:[
        {id:'first', label:'正式笔记', path:saved},
        {id:'second', label:'路线草稿', space_id:spaceId},
        {id:'third', label:'<img src=x onerror=alert(1)>', path:saved, quote:'未公开的附录'},
      ],
    })
    const choose = async picker => {
      const rows = picker.app.locator('.mu-picker-row')
      assert.equal(await rows.locator('img,script').count(), 0)
      await rows.nth(0).getByRole('checkbox').check()
      await rows.nth(1).getByRole('checkbox').check()
      assert.ok(await picker.app.locator('.mu-picker-confirm').isDisabled())
      await rows.nth(1).locator('.mu-picker-target').click()
    }
    const picker = await open(choices)
    await choose(picker)
    await picker.app.locator('.mu-picker-order').click()
    await picker.button('上移 路线草稿').click()
    await picker.replay()
    await picker.button('展开').click()
    await picker.mode('fullscreen')
    await picker.button('收起').click()
    await picker.capture('space-select')
    await picker.button('确认选择').click()
    await picker.app.getByText('已发送所选范围', {exact:false}).waitFor()
    const messages = await picker.page.evaluate(() => window.messages)
    assert.equal(messages.length, 1)
    assert.ok(!messages[0].includes('未公开的附录'))
    const selected = JSON.parse(messages[0].split('\n').at(-1))
    assert.deepEqual(selected.options.map(item => item.id), ['second','first'])
    assert.equal(selected.targetId, 'second')
    const limited = await open(choices, {updateModelContext:{text:{}}}, ['inline'])
    await choose(limited)
    await limited.button('生成选择文本').click()
    const manual = await limited.app.locator('.mu-picker textarea').inputValue()
    assert.ok(manual.includes('版本尚未校验') && !manual.includes('未公开的附录'))
    assert.deepEqual(await limited.page.evaluate(() => [window.messages, !!window.decision]), [[],false])
    assert.equal(forwarded('mu_confirm_selection').length, 1)
    assert.equal((await read()).content, latest.markdown)
    assert.deepEqual(Object.keys(await notes()).sort(), [...Object.keys(initial),saved].sort())
    console.log('Explicit new-note save, picker ordering, target, privacy and manual fallback passed')

    // Force a genuine conflict by holding the editor's request at the host
    // until a second connection has changed the same revision.
    await edit.page.evaluate(() => {
      const forward = window.callMu
      window.callMu = async request => {
        if (request.name === 'mu_space_save') {
          window.callMu = forward
          await new Promise(resolve => { window.releaseSave = resolve })
        }
        return forward(request)
      }
    })
    await body.locator('.mu-md-strong').selectText()
    await edit.page.keyboard.insertText('本地起点')
    await edit.page.keyboard.press(process.platform === 'darwin' ? 'Meta+s' : 'Control+s')
    await edit.page.waitForFunction(() => !!window.releaseSave)
    await nextTurn('mu_space_save', {spaceId, revision:latest.revision, markdown:'另一张卡片'})
    await edit.page.evaluate(() => window.releaseSave())
    await edit.app.getByText('版本冲突').waitFor()
    await edit.replay()
    assert.match(await body.innerText(), /本地起点/)
    assert.equal((await nextTurn('mu_edit', {space_id:spaceId})).structuredContent.markdown, '另一张卡片')
    assert.equal((await read()).content, latest.markdown)
    console.log('Conflicting local text, remote draft and published note all preserved')

    const mixed = '雨后散步，梧桐、鸢尾与龘。'
    const sample = await nextTurn('mu_view', {markdown:mixed + '\n\n![x](https://example.invalid/track)', display_mode:'pip'})
    const fallback = await open(sample, {}, ['inline'])
    await fallback.mode('inline')
    await fallback.app.getByText(mixed, {exact:false}).first().waitFor()
    assert.equal(await fallback.app.locator('.mu-reference img, .mu-reference script').count(), 0)
    assert.ok(await fallback.button('画中画').isHidden())
    await fallback.capture('space-fonts')
  } catch (error) {
    if (process.env.MU_TRACE) for (const [index, page] of cards.entries()) {
      if (!page.isClosed()) await page.screenshot({path:path.join(process.env.MU_TRACE, 'space-failure-'+index+'.png')})
    }
    throw error
  } finally {
    await Promise.all(cards.map(page => page.close()))
  }
}
