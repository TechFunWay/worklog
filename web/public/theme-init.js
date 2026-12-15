// 在样式与 Vue 挂载之前先套用已保存的主题，避免首屏闪一下系统默认色。
// 单独成文件而不是内联在 index.html：安全头 script-src 'self' 会拦截内联脚本。
(function () {
  try {
    var mode = localStorage.getItem('worklog-theme-mode') || 'system';
    var brand = localStorage.getItem('worklog-theme-brand') || 'default';
    var dark = mode === 'dark' ||
      (mode === 'system' && window.matchMedia('(prefers-color-scheme: dark)').matches);
    var root = document.documentElement;
    root.classList.toggle('dark', dark);
    if (brand !== 'default') root.classList.add('brand-' + brand);
  } catch (e) { /* private mode or storage off — fall back to defaults */ }
})();
