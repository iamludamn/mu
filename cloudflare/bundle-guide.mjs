// Build-time inputs only. Workers have no checkout or filesystem at runtime.
import {readFile, writeFile} from 'node:fs/promises';

const files = ['SKILL.md', 'references/blocks.md', 'references/mail-delivery.md', 'agents/openai.yaml', 'scripts/measure.cjs'];
const guide = await Promise.all(files.map(async file =>
  [file, await readFile(new URL('../skills/mu-html/' + file, import.meta.url), 'utf8')]));
await writeFile(new URL('./src/guide.generated.js', import.meta.url),
  'export default new Map(' + JSON.stringify(guide) + ');\n');
