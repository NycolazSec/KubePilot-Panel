import clsx from 'clsx';
import { Activity, Boxes, Gauge, Layers, LogOut, Menu, Monitor, Moon, Network, Search, Server, Settings, Shield, Sun, User, Users, X } from 'lucide-react';
import { useEffect, useState } from 'react';
import { NavLink, Outlet, useLocation } from 'react-router-dom';
import { post } from '../api';
import { useAuth } from '../main';
import { t } from '../i18n';
import { getTheme, onThemeChange, setTheme, Theme } from '../lib/theme';
import CommandPalette, { useCommandPalette } from './CommandPalette';

export function Logo({ name, size = 28 }: { name: string; size?: number }) {
  return (
    <div className="flex min-w-0 items-center gap-2.5">
      <img src="/kubepilot.svg" alt="" width={size} height={size} className="shrink-0" />
      <span className="truncate text-[15px] font-semibold tracking-tight text-ink-100">{name}</span>
    </div>
  );
}

export type NavEntry = { to: string; icon: typeof Server; label: string; end?: boolean };

/** The navigation, shared by the sidebar and the command palette. */
export function useNav(): { label: string; items: NavEntry[] }[] {
  const { me } = useAuth();
  const sections = [{
    label: t('nav.workspace'),
    items: [
      ...(!me?.twoFactorRequired ? [{ to: '/', icon: Server, label: t('nav.servers'), end: true }] : []),
      { to: '/account', icon: User, label: t('nav.account') },
    ],
  }];
  if (me?.user.isAdmin && !me.twoFactorRequired) {
    sections.push({
      label: t('nav.admin'),
      items: [
        { to: '/admin', icon: Gauge, label: t('nav.overview'), end: true },
        { to: '/admin/servers', icon: Boxes, label: t('nav.servers') },
        { to: '/admin/users', icon: Users, label: t('nav.users') },
        { to: '/admin/templates', icon: Layers, label: t('nav.templates') },
        { to: '/admin/nodes', icon: Network, label: t('nav.nodes') },
        { to: '/admin/firewall', icon: Shield, label: t('nav.firewall') },
        { to: '/admin/activity', icon: Activity, label: t('nav.activity') },
        { to: '/admin/settings', icon: Settings, label: t('nav.settings') },
      ],
    });
  }
  return sections;
}

function Item({ to, icon: Icon, label, end }: NavEntry) {
  return (
    <NavLink to={to} end={end}
      className={({ isActive }) => clsx('group flex h-8 items-center gap-2.5 rounded-lg px-2.5 text-[13px] font-medium transition-colors',
        isActive ? 'bg-ink-850 text-ink-100 shadow-card ring-1 ring-ink-700' : 'text-ink-300 hover:bg-ink-750/70 hover:text-ink-100')}>
      {({ isActive }) => <><Icon className={clsx('h-4 w-4 shrink-0', isActive ? 'text-brand-400' : 'text-ink-400 group-hover:text-ink-300')} /><span className="truncate">{label}</span></>}
    </NavLink>
  );
}

/** Light / dark / system, as a small segmented control. */
export function ThemeSwitch({ className }: { className?: string }) {
  const [theme, set] = useState<Theme>(getTheme());
  useEffect(() => onThemeChange(() => set(getTheme())), []);
  const opts: { id: Theme; icon: typeof Sun; label: string }[] = [
    { id: 'light', icon: Sun, label: t('theme.light') },
    { id: 'dark', icon: Moon, label: t('theme.dark') },
    { id: 'system', icon: Monitor, label: t('theme.system') },
  ];
  return (
    <div role="radiogroup" aria-label={t('theme.label')} className={clsx('inline-flex items-center rounded-lg border border-ink-700 bg-ink-900 p-0.5', className)}>
      {opts.map((o) => (
        <button key={o.id} type="button" role="radio" aria-checked={theme === o.id} title={o.label} aria-label={o.label} onClick={() => setTheme(o.id)}
          className={clsx('inline-flex h-6 w-7 items-center justify-center rounded-md transition-colors',
            theme === o.id ? 'bg-ink-850 text-ink-100 shadow-card ring-1 ring-ink-700' : 'text-ink-400 hover:text-ink-200')}>
          <o.icon className="h-3.5 w-3.5" />
        </button>
      ))}
    </div>
  );
}

export default function Layout() {
  const { me, setMe } = useAuth();
  const [open, setOpen] = useState(false);
  const palette = useCommandPalette();
  const loc = useLocation();
  const sections = useNav();
  const logout = async () => {
    await post('/auth/logout').catch(() => {});
    setMe(null);
  };
  const name = me?.panelName || 'KubePilot';
  const mac = /Mac|iPhone|iPad/.test(navigator.platform);

  const nav = (
    <nav onClick={() => setOpen(false)} className="space-y-6">
      {sections.map((s) => (
        <div key={s.label}>
          <p className="mb-1.5 px-2.5 text-2xs font-medium uppercase tracking-wider text-ink-500">{s.label}</p>
          <div className="flex flex-col gap-0.5">{s.items.map((it) => <Item key={it.to} {...it} />)}</div>
        </div>
      ))}
    </nav>
  );

  const search = (
    <button type="button" onClick={() => { setOpen(false); palette.show(); }}
      className="flex h-8 w-full items-center gap-2 rounded-lg border border-ink-700 bg-ink-850 px-2.5 text-[13px] text-ink-400 shadow-card transition-colors hover:border-ink-600 hover:text-ink-300">
      <Search className="h-3.5 w-3.5" />
      <span className="flex-1 text-left">{t('palette.open')}</span>
      <span className="flex gap-0.5"><kbd className="kbd">{mac ? '⌘' : 'Ctrl'}</kbd><kbd className="kbd">K</kbd></span>
    </button>
  );

  const userBox = (
    <div className="space-y-2.5">
      <div className="flex items-center gap-2.5 px-1">
        <div className="flex h-8 w-8 shrink-0 items-center justify-center rounded-full bg-gradient-to-br from-brand-500 to-brand-700 text-2xs font-semibold text-white">
          {me?.user.username.slice(0, 2).toUpperCase()}
        </div>
        <div className="min-w-0 flex-1 leading-tight">
          <p className="truncate text-[13px] font-medium text-ink-100">{me?.user.username}</p>
          <p className="truncate text-2xs text-ink-400">{me?.user.isAdmin ? t('role.admin') : t('role.user')}</p>
        </div>
        <button onClick={logout} title={t('nav.logout')} aria-label={t('nav.logout')} className="rounded-md p-1.5 text-ink-400 transition-colors hover:bg-ink-750 hover:text-ink-100"><LogOut className="h-4 w-4" /></button>
      </div>
      <div className="flex items-center justify-between gap-2 px-1">
        <span className="truncate text-2xs text-ink-500">v{me?.version}</span>
        <ThemeSwitch />
      </div>
    </div>
  );

  return (
    <div className="flex min-h-full bg-ink-900">
      <aside className="sticky top-0 hidden h-screen w-64 shrink-0 flex-col border-r border-ink-700 bg-ink-950 lg:flex">
        <div className="flex h-14 items-center px-4"><Logo name={name} /></div>
        <div className="px-3 pb-3">{search}</div>
        <div className="flex-1 overflow-y-auto px-3 py-2">{nav}</div>
        <div className="border-t border-ink-700 p-3">{userBox}</div>
      </aside>

      <div className="fixed inset-x-0 top-0 z-40 flex h-14 items-center justify-between gap-2 border-b border-ink-700 bg-ink-950/90 px-4 backdrop-blur lg:hidden">
        <Logo name={name} />
        <div className="flex items-center gap-1">
          <button onClick={() => palette.show()} aria-label={t('palette.open')} className="rounded-md p-2 text-ink-300 hover:bg-ink-750"><Search className="h-5 w-5" /></button>
          <button onClick={() => setOpen(!open)} aria-label={t('nav.menu')} className="rounded-md p-2 text-ink-300 hover:bg-ink-750">{open ? <X className="h-5 w-5" /> : <Menu className="h-5 w-5" />}</button>
        </div>
      </div>
      {open && (
        <div className="fixed inset-x-0 top-14 z-40 max-h-[calc(100vh-3.5rem)] animate-fade-in overflow-y-auto border-b border-ink-700 bg-ink-950 p-3 shadow-pop lg:hidden">
          {nav}
          <div className="mt-4 border-t border-ink-700 pt-3">{userBox}</div>
        </div>
      )}

      <main key={loc.pathname.split('/').slice(0, 3).join('/')} className="min-w-0 flex-1 px-4 pb-14 pt-20 sm:px-6 lg:px-10 lg:pt-9">
        <div className="mx-auto max-w-[1240px] animate-fade-in"><Outlet /></div>
      </main>
      <CommandPalette {...palette} onLogout={logout} />
    </div>
  );
}
