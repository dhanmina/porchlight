// Runs before the page is drawn, so a dark page never flashes white.
const dark = matchMedia('(prefers-color-scheme: dark)');
function showTheme(choice) {
  try {
    if (choice) localStorage.setItem('theme', choice);
    else choice = localStorage.getItem('theme');
  } catch {}
  const isDark = choice === 'dark' || (choice !== 'light' && dark.matches);
  document.documentElement.dataset.theme = isDark ? 'dark' : 'light';
  document.querySelector('meta[name=theme-color]').setAttribute('content', isDark ? '#111514' : '#f5f7f6');
}
dark.addEventListener('change', () => showTheme());
showTheme();
