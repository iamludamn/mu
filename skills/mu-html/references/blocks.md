# Mu document patterns

Use ordinary HTML inside a closed `mu-html` fence. Every example line below is a fragment. Repeat its row element with actual data. Size estimates are pixels before wrapping, for a 696 px desktop frame or 330 px narrow frame. Add 22 px per extra line (28 for prose), plus about 4 px tolerance per block. Use natural units and write the conclusion in nearby Markdown.

## Numbers and comparisons

```html
<dl class="metrics"><div><dt>投递成功</dt><dd>98.2%<small>上周 97.8%</small></dd></div><div><dt>重试</dt><dd>12 次</dd></div></dl>
<dl class="facts"><div><dt>保留期限</dt><dd>签收后 30 天<small>仅限临时副本</small></dd></div></dl>
<dl class="bars"><div><dt>已复核</dt><dd><progress value="42" max="60" aria-label="已复核"></progress></dd><dd>42 / 60</dd></div></dl>
<div class="formula">T = t<sub>1</sub> + t<sub>2</sub><small>单位为秒</small></div>
```

Use metrics for two or three short headline values (80 px or 102 with notes, 98 at narrow width). Facts are key/value rows (39 each, plus 22 per line for a direct `small` annotation inside `dd`). Keep a translation or definition on this separate line. Bars compare nonnegative values on the same scale (34 each). Print the value as text, give each progress an accessible name and use the same maximum. For exact matrices use a table with a header (39 per row + 1), align numeric cells to the right. For long labels, shorten only the display name, define it in prose and check both widths. A formula with its explanation takes 76 px. Prefer text or a table for negative numbers.

## Events, instructions and agent reports

```html
<ol class="steps"><li><strong>核对编号</strong><small>对照交接单</small></li></ol>
<ol class="timeline"><li><time>09:20</time>开始处理<small>收到第一封信</small></li></ol>
<ol class="trace"><li><time>09:23</time><div>读取目录<small>发现两个重复文件</small></div></li></ol>
<ul class="conversation"><li><b>编辑</b><span>保留原来的标题。</span></li></ul>
<div class="changes"><s>旧标题</s><div>新标题</div></div>
```

Steps show order, a timeline shows when, a trace records observed tool outcomes, conversation attributes a short exchange. Report only visible outputs. No simulated buttons, private reasoning or invented live actions. Changes show old and new text, 22 per line plus 6 between. Steps and timeline take 22 per line + 14 between items. Trace and conversation take 39 per row + 22 per extra line. Use a short time or speaker. Choose `--key:4em` for HH:MM and at least `5em` for HH:MM:SS. If a filename or mixed-script line wraps, check for stranded punctuation and one-character final lines. Keep units with values using a nonbreaking space where appropriate.

## Lists and grouping

```html
<ul class="entries"><li><header><strong>附录</strong><span class="badge">校对中</span></header><small>核对页码</small></li></ul>
<ol class="sources"><li>资料名称<small>作者、日期和页码</small></li></ol>
<ul class="tree"><li>档案<ul><li>底稿</li><li>定稿</li></ul></li></ul>
<code class="identifier">archive.<wbr>recording.<wbr>transcript.<wbr>source_revision</code>
<aside class="callout"><header>例外</header>假日顺延一天。</aside>
<div class="columns"><section>甲方案</section><section>乙方案</section></div>
```

Entries and numbered sources take 39 per single line item + 22 per additional line. Do not fabricate citations. A tree uses 26 per row. A callout is a short exception or decision, 24 per line + 4. Put longer prose in Markdown.

Use `code.identifier` for a long literal path or key. Place `<wbr>` after a dot or slash to prefer natural breaks without inserting spaces into the copyable text. Verify the joined text against the original key. Allow 21 px per line. In a change list, the built-in plus, minus and strike-through already identify old and new. Avoid doubling these marks with colored borders. Set a value and unit on the same short line, and move long billing conditions into the note below.

Use `.flow` for vertical groups or `.columns` for two related alternatives. Both use `--gap:16px`. Columns stack at 480 px, so desktop height is the taller column and narrow height is their sum plus the gap. Set `--key` on a facts, trace, conversation or bars list for label width and `--value` on bars for the printed value. Use `--accent` for a purposeful emphasis. Prefer unboxed groups. Use one `.card` only when the content needs an outer boundary. Plain HTML and local CSS may extend the patterns.
