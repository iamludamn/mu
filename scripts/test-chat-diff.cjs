// Exercise the same sandboxed resource and real tool results as test-mcp-app.
// Only read the existing fixture for the legacy tools. Never accept a proposal.
const assert = require('node:assert/strict')

async function palette(app, inline) {
  const rows = app.locator(inline ? '.mu-patch-lines:visible > div' : '.mu-changes .before, .mu-changes .after')
  await rows.first().waitFor()
  return rows.evaluateAll((cells, inline) => cells.map(cell => {
    const style = getComputedStyle(cell)
    const sign = inline ? getComputedStyle(cell.querySelector('span')) : getComputedStyle(cell, '::before')
    const colors = [style.color, style.backgroundColor, sign.color]
    if (inline) {
      // Canvas resolves color-mix() without relying on CSS serialization.
      const mark = getComputedStyle(cell.querySelector('mark'))
      const ctx = document.createElement('canvas').getContext('2d')
      ctx.fillStyle = mark.backgroundColor
      ctx.fillRect(0, 0, 1, 1)
      ctx.globalAlpha = .19
      ctx.fillStyle = sign.color
      ctx.fillRect(1, 0, 1, 1)
      const pixels = ctx.getImageData(0, 0, 2, 1).data
      if (mark.color !== style.color || pixels.slice(0, 4).some((v, i) => Math.abs(v - pixels[i + 4]) > 1)) {
        throw Error('Character highlight must tint the row with its own sign color and keep the prose color')
      }
    }
    return colors
  }), inline)
}

module.exports = async function checkChatDiff({mount, call, client}) {
  const path = '随笔/散步路线.md'
  const {content, revision} = (await call('read_note', {path})).structuredContent
  const {spaceId, revision:version} = (await call('mu_edit', {markdown:content})).structuredContent
  const quote = content.split('\n')[0], replacement = '# 雨后的河堤'
  const expected = {}
  for (const [tool, source] of [['propose_edit', {path, revision}], ['mu_propose', {space_id:spaceId, revision:version}]]) {
    for (const whole of [true, false]) {
      const change = whole ? {content:content.replace(quote, replacement)} : {quote, replacement}
      const result = await call(tool, {...source, ...change, summary:'调整散步标题'})
      const {page, app} = await mount(result, request => {
        assert.equal(request.name, 'mu_space_read')
        return client.callTool(request)
      })
      try {
        const legacyReview = tool === 'propose_edit' && whole
        for (const theme of ['light', 'dark']) {
          await page.evaluate(theme => window.bridge.setHostContext({theme}), theme)
          await app.locator('html[data-theme=' + theme + ']').waitFor()
          const colors = await palette(app, !legacyReview)
          if (legacyReview) {
            // The original side-by-side review defines each theme's palette.
            assert.equal(colors.length, 2)
            assert.notEqual(colors[0][1], colors[1][1])
            assert.notEqual(colors[0][2], colors[1][2])
            expected[theme] = colors
          } else assert.deepEqual(colors, expected[theme], tool + ' ' + theme)
          if (tool === 'mu_propose') {
            await app.getByRole('button', {name:'展开', exact:true}).click()
            assert.deepEqual(await palette(app, false), expected[theme])
            await app.getByRole('button', {name:'收起', exact:true}).click()
          }
        }
      } finally { await page.close() }
    }
  }
  assert.notDeepEqual(expected.light, expected.dark)
  console.log('Chat passage and whole-document colors match Mu review in light and dark themes')
}
