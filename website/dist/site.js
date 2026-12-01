const themeButton = document.querySelector('.theme');
function showTheme(dark) {
  document.documentElement.dataset.mode = dark ? 'dark' : 'light';
  const label = dark ? '切换至浅色 Paper' : '切换至深色 Paper';
  themeButton.setAttribute('aria-label', label);
  themeButton.title = label;
  themeButton.querySelector('use').setAttribute('href', dark ? '#sun' : '#moon');
  document.querySelector('[name="theme-color"]').content = dark ? '#252420' : '#f3f1ec';
}
let saved;
try { saved = localStorage.getItem('mu-paper-mode'); } catch {}
showTheme(saved === 'dark');
themeButton.hidden = false;
themeButton.addEventListener('click', () => {
  showTheme(document.documentElement.dataset.mode !== 'dark');
  try { localStorage.setItem('mu-paper-mode', document.documentElement.dataset.mode); } catch {}
});
const shots = {
  editor: ['写作页', 'Mu 的 Paper 写作页，正在编辑《沿河的慢行笔记》', '编辑器将正文收在 700 像素的阅读宽度内。停笔半秒，修改就保存到本地。'],
  library: ['资料库', 'Mu 的 Paper 资料库按最近修改时间排列笔记卡片', '在卡片和列表之间切换。按文件夹筛选，或用标题和正文中的一个词找到笔记。']
};
const controls = document.querySelector('.switches');
controls.hidden = false;
controls.addEventListener('click', event => {
  const button = event.target.closest('[data-shot]');
  if (!button) return;
  const key = button.dataset.shot;
  const [label, alt, description] = shots[key];
  const image = document.querySelector('#shot');
  image.src = 'assets/' + key + '.webp';
  image.alt = alt;
  document.querySelector('#shot-label').textContent = 'Paper · ' + label;
  document.querySelector('#shot-desc').textContent = description;
  for (const option of controls.children) option.setAttribute('aria-pressed', String(option === button));
});
