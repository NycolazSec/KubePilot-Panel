// The interface's theme: light, dark, or the system's (default). Saved per browser.
export type Theme = 'system' | 'light' | 'dark';

const KEY = 'kubepilot.theme';
const listeners = new Set<() => void>();

export function getTheme(): Theme {
  const v = localStorage.getItem(KEY);
  return v === 'light' || v === 'dark' ? v : 'system';
}

/** Whether the page shows the dark theme right now. */
export function isDark(): boolean {
  const th = getTheme();
  return th === 'dark' || (th === 'system' && matchMedia('(prefers-color-scheme: dark)').matches);
}

export function applyTheme(): void {
  const th = getTheme();
  const el = document.documentElement;
  el.classList.toggle('light', th === 'light');
  el.classList.toggle('dark', th === 'dark');
}

export function setTheme(th: Theme): void {
  if (th === 'system') localStorage.removeItem(KEY);
  else localStorage.setItem(KEY, th);
  applyTheme();
  listeners.forEach((l) => l());
}

export function onThemeChange(l: () => void): () => void {
  listeners.add(l);
  const mq = matchMedia('(prefers-color-scheme: dark)');
  mq.addEventListener('change', l);
  return () => { listeners.delete(l); mq.removeEventListener('change', l); };
}
