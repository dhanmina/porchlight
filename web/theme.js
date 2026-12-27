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

// After an update the page loads itself again. Until it is ready it looks like it did before,
// so nothing blinks. This runs as soon as the empty page is there, before anyone sees it.
try {
  const before = sessionStorage.getItem('before');
  sessionStorage.removeItem('before');
  if (before) {
    const wait = new MutationObserver(() => {
      const place = document.getElementById('app');
      if (!place) return;
      wait.disconnect();
      if (!place.childElementCount) place.innerHTML = before;
    });
    wait.observe(document.documentElement, { childList: true, subtree: true });
  }
} catch {
  // some browsers keep nothing, and then the page is empty for a moment
}
