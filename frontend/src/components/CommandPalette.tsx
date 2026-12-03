import clsx from 'clsx';
import { ArrowRight, CornerDownLeft, LogOut, Monitor, Moon, Search, Server as ServerIcon, Sun } from 'lucide-react';
import React, { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { useNavigate } from 'react-router-dom';
import { get, Server } from '../api';
import { t } from '../i18n';
import { setTheme } from '../lib/theme';
import { useNav } from './Layout';
import { StatusDot } from './ui';

/** Open/close state of the command palette, and its shortcut: Ctrl+K / ⌘K anywhere. */
export function useCommandPalette() {
  const [open, setOpen] = useState(false);
  useEffect(() => {
    const h = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setOpen((o) => !o);
      }
    };
    window.addEventListener('keydown', h);
    return () => window.removeEventListener('keydown', h);
  }, []);
  return { open, show: useCallback(() => setOpen(true), []), hide: useCallback(() => setOpen(false), []) };
}

type Entry = { id: string; group: string; label: string; hint?: React.ReactNode; icon: React.ReactNode; run: () => void; keywords?: string };

// accents and case don't matter when searching
const fold = (s: string) => s.normalize('NFD').replace(/[̀-ͯ]/g, '').toLowerCase();

/** Ctrl+K: jump to a server or a page, switch the theme, sign out — from the keyboard. */
export default function CommandPalette({ open, hide, onLogout }: { open: boolean; hide: () => void; onLogout: () => void }) {
  const nav = useNavigate();
  const sections = useNav();
  const [q, setQ] = useState('');
  const [sel, setSel] = useState(0);
  const [servers, setServers] = useState<Server[]>([]);
  const list = useRef<HTMLDivElement>(null);

  useEffect(() => {
    if (!open) return;
    setQ('');
    setSel(0);
    get<Server[]>('/servers').then(setServers).catch(() => setServers([]));
  }, [open]);

  const entries = useMemo<Entry[]>(() => {
    const go = (to: string) => () => { hide(); nav(to); };
    const out: Entry[] = servers.map((s) => ({
      id: 's:' + s.id, group: t('nav.servers'), label: s.name, keywords: `${s.id} ${s.address ?? ''} ${s.template ?? ''}`,
      icon: <ServerIcon className="h-4 w-4" />, run: go(`/server/${s.id}`),
      hint: <span className="flex items-center gap-1.5">{s.state && <StatusDot status={s.state.status} />}<span className="font-mono">{s.address || s.id}</span></span>,
    }));
    for (const sec of sections) {
      for (const it of sec.items) {
        out.push({ id: 'p:' + it.to, group: t('palette.pages'), label: it.label, hint: sec.label, icon: <it.icon className="h-4 w-4" />, run: go(it.to) });
      }
    }
    const theme = (th: 'light' | 'dark' | 'system') => () => { setTheme(th); hide(); };
    out.push(
      { id: 'a:light', group: t('palette.actions'), label: t('palette.themeLight'), icon: <Sun className="h-4 w-4" />, run: theme('light'), keywords: 'theme clair light' },
      { id: 'a:dark', group: t('palette.actions'), label: t('palette.themeDark'), icon: <Moon className="h-4 w-4" />, run: theme('dark'), keywords: 'theme sombre dark' },
      { id: 'a:system', group: t('palette.actions'), label: t('palette.themeSystem'), icon: <Monitor className="h-4 w-4" />, run: theme('system'), keywords: 'theme systeme system' },
      { id: 'a:logout', group: t('palette.actions'), label: t('nav.logout'), icon: <LogOut className="h-4 w-4" />, run: () => { hide(); onLogout(); } },
    );
    const needle = fold(q.trim());
    return needle ? out.filter((e) => fold(`${e.label} ${e.keywords ?? ''}`).includes(needle)) : out;
  }, [servers, sections, q, nav, hide, onLogout]);

  useEffect(() => { setSel(0); }, [q]);
  useEffect(() => {
    list.current?.querySelector(`[data-i="${sel}"]`)?.scrollIntoView({ block: 'nearest' });
  }, [sel]);

  if (!open) return null;

  const onKey = (e: React.KeyboardEvent) => {
    if (e.key === 'ArrowDown') { e.preventDefault(); setSel((i) => Math.min(entries.length - 1, i + 1)); }
    else if (e.key === 'ArrowUp') { e.preventDefault(); setSel((i) => Math.max(0, i - 1)); }
    else if (e.key === 'Enter') { e.preventDefault(); entries[sel]?.run(); }
    else if (e.key === 'Escape') { e.preventDefault(); hide(); }
  };

  let lastGroup = '';
  return (
    <div className="fixed inset-0 z-[70] flex items-start justify-center bg-black/40 px-3 pt-[12vh] backdrop-blur-[2px] animate-fade-in" onMouseDown={(e) => e.target === e.currentTarget && hide()}>
      <div role="dialog" aria-modal="true" aria-label={t('palette.open')} className="w-full max-w-xl animate-pop-in overflow-hidden rounded-xl border border-ink-700 bg-ink-850 shadow-pop">
        <div className="flex items-center gap-2.5 border-b border-ink-700 px-4">
          <Search className="h-4 w-4 shrink-0 text-ink-400" />
          <input autoFocus value={q} onChange={(e) => setQ(e.target.value)} onKeyDown={onKey} placeholder={t('palette.placeholder')}
            role="combobox" aria-expanded="true" aria-controls="kp-palette-list" aria-activedescendant={entries[sel] ? `kp-pal-${sel}` : undefined}
            className="h-12 min-w-0 flex-1 bg-transparent text-[15px] text-ink-100 outline-none placeholder:text-ink-500" />
          <kbd className="kbd">Esc</kbd>
        </div>
        <div ref={list} id="kp-palette-list" role="listbox" className="max-h-[min(420px,60vh)] overflow-y-auto p-1.5">
          {entries.length === 0 && <p className="px-3 py-8 text-center text-[13px] text-ink-400">{t('palette.nothing')}</p>}
          {entries.map((e, i) => {
            const head = e.group !== lastGroup ? e.group : '';
            lastGroup = e.group;
            return (
              <React.Fragment key={e.id}>
                {head && <p className="px-2.5 pb-1 pt-2.5 text-2xs font-medium uppercase tracking-wider text-ink-500">{head}</p>}
                <button type="button" id={`kp-pal-${i}`} data-i={i} role="option" aria-selected={i === sel} onMouseMove={() => setSel(i)} onClick={e.run}
                  className={clsx('flex h-10 w-full items-center gap-3 rounded-lg px-2.5 text-left text-[13px]', i === sel ? 'bg-ink-750 text-ink-100' : 'text-ink-200')}>
                  <span className={clsx('shrink-0', i === sel ? 'text-brand-400' : 'text-ink-400')}>{e.icon}</span>
                  <span className="min-w-0 flex-1 truncate font-medium">{e.label}</span>
                  {e.hint && <span className="hidden max-w-[45%] truncate text-xs text-ink-400 sm:inline">{e.hint}</span>}
                  {i === sel && <ArrowRight className="h-3.5 w-3.5 shrink-0 text-ink-400" />}
                </button>
              </React.Fragment>
            );
          })}
        </div>
        <div className="flex items-center gap-4 border-t border-ink-700 bg-ink-900/60 px-4 py-2 text-2xs text-ink-400">
          <span className="flex items-center gap-1"><kbd className="kbd">↑</kbd><kbd className="kbd">↓</kbd>{t('palette.move')}</span>
          <span className="flex items-center gap-1"><kbd className="kbd"><CornerDownLeft className="h-3 w-3" /></kbd>{t('palette.go')}</span>
        </div>
      </div>
    </div>
  );
}
