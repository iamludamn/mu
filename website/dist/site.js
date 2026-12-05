const shots = {
  editor: ['写作页', 'Mu 0.12.1 的写作页，正在编辑《沿河的慢行笔记》', '编辑器将正文收在 700 像素的阅读宽度内。停笔半秒，修改就保存到本地。'],
  library: ['资料库', 'Mu 0.12.1 的资料库按最近修改时间排列笔记卡片', '在卡片和列表之间切换。按文件夹筛选，或用标题和正文中的一个词找到笔记。']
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
  document.querySelector('#shot-label').textContent = '0.12.1 · ' + label;
  document.querySelector('#shot-desc').textContent = description;
  for (const option of controls.children) option.setAttribute('aria-pressed', String(option === button));
});
