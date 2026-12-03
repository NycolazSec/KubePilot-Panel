import clsx from 'clsx';
import { Activity, Boxes, ChevronDown, ChevronRight, Gauge, Layers, LogOut, Menu, Monitor, Moon, Network, Search, Server, Settings, Shield, Sun, User, Users, X } from 'lucide-react';
import { createContext, useContext, useEffect, useRef, useState } from 'react';
import { Link, NavLink, Outlet, useLocation, useMatch } from 'react-router-dom';
import { post } from '../api';
import { useAuth } from '../main';
import { t } from '../i18n';
import { getTheme, onThemeChange, setTheme, Theme } from '../lib/theme';
import CommandPalette, { useCommandPalette } from './CommandPalette';

// The frame of every signed-in page: a navy sidebar (the logo's tile) with the navigation, a top bar with
// where you are (breadcrumb) and your account menu, then the page.

export function Logo({ name, size = 30, light }: { name: string; size?: number; light?: boolean }) {
  return (
    <div className="flex min-w-0 items-center gap-2.5">
      <img src="/kubepilot.svg" alt="" width={size} height={size} className="shrink-0" />
      <span className={clsx('truncate text-[15px] font-semibold tracking-tight', light ? 'text-white' : 'text-ink-100')}>{name}</span>
    </div>
  );
}

export type NavEntry = { to: string; icon: typeof Server; label: string; end?: boolean };

/** The navigation, shared by the sidebar, the breadcrumb and the command palette. */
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

/** One link of the sidebar (also used by the server's own navigation). */
export function SideLink({ to, icon: Icon, label, end, onClick }: NavEntry & { onClick?: () => void }) {
  return (
    <NavLink to={to} end={end} onClick={onClick}
      className={({ isActive }) => clsx('group relative flex h-8 items-center gap-3 rounded-md px-3 text-[13px] font-medium transition-colors',
        isActive ? 'bg-white/[.08] text-white' : 'text-white/60 hover:bg-white/[.04] hover:text-white/90')}>
      {({ isActive }) => <>
        {isActive && <span aria-hidden className="brand-gradient absolute inset-y-1.5 left-0 w-[3px] rounded-r-full" />}
        <Icon className={clsx('h-[17px] w-[17px] shrink-0', isActive ? 'text-[#b3a8ff]' : 'text-white/40 group-hover:text-white/70')} strokeWidth={1.9} />
        <span className="truncate">{label}</span>
      </>}
    </NavLink>
  );
}

export function SideSection({ label, children }: { label?: string; children: React.ReactNode }) {
  return (
    <div>
      {label && <p className="mb-1.5 px-3 text-[11px] font-semibold uppercase tracking-[.08em] text-white/30">{label}</p>}
      <div className="flex flex-col gap-0.5">{children}</div>
    </div>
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
    <div role="radiogroup" aria-label={t('theme.label')} className={clsx('inline-flex items-center rounded-md border border-ink-700 bg-ink-900 p-0.5', className)}>
      {opts.map((o) => (
        <button key={o.id} type="button" role="radio" aria-checked={theme === o.id} title={o.label} aria-label={o.label} onClick={() => setTheme(o.id)}
          className={clsx('inline-flex h-6 w-7 items-center justify-center rounded-[5px] transition-colors',
            theme === o.id ? 'bg-ink-850 text-ink-100 shadow-card ring-1 ring-ink-700' : 'text-ink-400 hover:text-ink-200')}>
          <o.icon className="h-3.5 w-3.5" />
        </button>
      ))}
    </div>
  );
}

// ---------- what pages can tell the frame

export type Crumb = { label: string; to?: string };
type FrameCtx = { slot: HTMLElement | null; setTrail: (trail: Crumb[] | null) => void; closeMenu: () => void };
const Frame = createContext<FrameCtx>({ slot: null, setTrail: () => {}, closeMenu: () => {} });

/** Where a page can put its own sidebar navigation (a server's sections), with createPortal. */
export const useFrame = () => useContext(Frame);

/** Sets the breadcrumb while the calling page is shown (by default it comes from the navigation). */
export function useBreadcrumb(trail: Crumb[] | null) {
  const { setTrail } = useContext(Frame);
  const key = JSON.stringify(trail);
  useEffect(() => {
    setTrail(trail);
    return () => setTrail(null);
  }, [key]); // eslint-disable-line react-hooks/exhaustive-deps
}

function Avatar({ name, className }: { name: string; className?: string }) {
  return (
    <span className={clsx('brand-gradient flex shrink-0 items-center justify-center rounded-full font-semibold text-white', className)}>
      {name.slice(0, 2).toUpperCase()}
    </span>
  );
}

function AccountMenu({ onLogout }: { onLogout: () => void }) {
  const { me } = useAuth();
  const [open, setOpen] = useState(false);
  const box = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) return;
    const down = (e: MouseEvent) => { if (!box.current?.contains(e.target as Node)) setOpen(false); };
    const key = (e: KeyboardEvent) => e.key === 'Escape' && setOpen(false);
    document.addEventListener('mousedown', down);
    document.addEventListener('keydown', key);
    return () => { document.removeEventListener('mousedown', down); document.removeEventListener('keydown', key); };
  }, [open]);
  const name = me?.user.username ?? '';
  return (
    <div ref={box} className="relative">
      <button type="button" onClick={() => setOpen(!open)} aria-haspopup="menu" aria-expanded={open}
        className="flex h-9 items-center gap-2 rounded-md pl-1 pr-2 transition-colors hover:bg-ink-750">
        <Avatar name={name} className="h-7 w-7 text-[11px]" />
        <span className="hidden max-w-[140px] truncate text-[13px] font-medium text-ink-200 sm:block">{name}</span>
        <ChevronDown className="h-3.5 w-3.5 text-ink-400" />
      </button>
      {open && (
        <div role="menu" className="absolute right-0 top-11 z-50 w-64 animate-pop-in overflow-hidden rounded-lg border border-ink-700 bg-ink-850 shadow-pop">
          <div className="flex items-center gap-3 border-b border-ink-700 px-4 py-3.5">
            <Avatar name={name} className="h-9 w-9 text-xs" />
            <div className="min-w-0 leading-tight">
              <p className="truncate text-[13px] font-semibold text-ink-100">{name}</p>
              <p className="mt-0.5 truncate text-xs text-ink-400">{me?.user.isAdmin ? t('role.admin') : t('role.user')}</p>
            </div>
          </div>
          <div className="p-1.5">
            <Link role="menuitem" to="/account" onClick={() => setOpen(false)} className="flex h-9 items-center gap-2.5 rounded-md px-2.5 text-[13px] text-ink-200 hover:bg-ink-750">
              <User className="h-4 w-4 text-ink-400" />{t('nav.account')}
            </Link>
            <div className="flex h-10 items-center justify-between gap-2 px-2.5 text-[13px] text-ink-200">
              <span>{t('theme.label')}</span><ThemeSwitch />
            </div>
          </div>
          <div className="border-t border-ink-700 p-1.5">
            <button role="menuitem" type="button" onClick={onLogout} className="flex h-9 w-full items-center gap-2.5 rounded-md px-2.5 text-[13px] text-ink-200 hover:bg-ink-750">
              <LogOut className="h-4 w-4 text-ink-400" />{t('nav.logout')}
            </button>
          </div>
          <p className="border-t border-ink-700 bg-ink-900/60 px-4 py-2 text-[11px] text-ink-500">KubePilot {me?.version ? `v${me.version}` : ''}</p>
        </div>
      )}
    </div>
  );
}

export default function Layout() {
  const { me, setMe } = useAuth();
  const [open, setOpen] = useState(false); // the sidebar, on small screens
  const [slot, setSlot] = useState<HTMLElement | null>(null);
  const [trail, setTrail] = useState<Crumb[] | null>(null);
  const palette = useCommandPalette();
  const loc = useLocation();
  const sections = useNav();
  const inServer = !!useMatch('/server/:id/*');
  const logout = async () => {
    await post('/auth/logout').catch(() => {});
    setMe(null);
  };
  const name = me?.panelName || 'KubePilot';
  const mac = /Mac|iPhone|iPad/.test(navigator.platform);
  useEffect(() => setOpen(false), [loc.pathname]);

  // the default breadcrumb: the navigation entry of this page, under its section
  let crumbs: Crumb[] = trail ?? [];
  if (!trail) {
    for (const s of sections) {
      const hit = s.items.find((it) => (it.end ? loc.pathname === it.to : loc.pathname.startsWith(it.to)));
      if (hit) { crumbs = s.label === t('nav.admin') ? [{ label: s.label, to: '/admin' }, { label: hit.label }] : [{ label: hit.label }]; break; }
    }
  }

  const search = (
    <button type="button" onClick={() => { setOpen(false); palette.show(); }}
      className="flex h-9 w-full items-center gap-2.5 rounded-md border border-white/10 bg-white/[.04] px-3 text-[13px] text-white/45 transition-colors hover:border-white/20 hover:text-white/70">
      <Search className="h-4 w-4" />
      <span className="flex-1 text-left">{t('palette.open')}</span>
      <span className="flex gap-0.5"><kbd className="kbd">{mac ? '⌘' : 'Ctrl'}</kbd><kbd className="kbd">K</kbd></span>
    </button>
  );

  return (
    <Frame.Provider value={{ slot, setTrail, closeMenu: () => setOpen(false) }}>
      <div className="flex min-h-full bg-ink-900">
        {open && <div className="fixed inset-0 z-40 animate-fade-in bg-[rgb(7_8_13/.5)] lg:hidden" onClick={() => setOpen(false)} />}
        <aside className={clsx('sidebar fixed inset-y-0 left-0 z-50 flex w-64 shrink-0 flex-col border-r transition-transform lg:sticky lg:top-0 lg:h-screen lg:translate-x-0',
          open ? 'translate-x-0' : '-translate-x-full')}>
          <div className="flex h-16 shrink-0 items-center justify-between gap-2 px-5">
            <Link to="/" className="min-w-0"><Logo name={name} light /></Link>
            <button onClick={() => setOpen(false)} aria-label={t('common.close')} className="rounded-md p-1.5 text-white/50 hover:bg-white/[.06] hover:text-white lg:hidden"><X className="h-5 w-5" /></button>
          </div>
          <div className="px-3 pb-4">{search}</div>
          <div className="min-h-0 flex-1 overflow-y-auto px-3 pb-4 [scrollbar-color:rgb(255_255_255/.12)_transparent]">
            {inServer ? <div ref={setSlot} /> : (
              <nav className="space-y-6">
                {sections.map((s) => (
                  <SideSection key={s.label} label={s.label}>{s.items.map((it) => <SideLink key={it.to} {...it} />)}</SideSection>
                ))}
              </nav>
            )}
          </div>
        </aside>

        <div className="flex min-w-0 flex-1 flex-col">
          <header className="sticky top-0 z-30 flex h-16 shrink-0 items-center gap-3 border-b border-ink-700 bg-ink-850/90 px-4 backdrop-blur sm:px-6 lg:px-8">
            <button onClick={() => setOpen(true)} aria-label={t('nav.menu')} className="-ml-1 rounded-md p-2 text-ink-300 hover:bg-ink-750 lg:hidden"><Menu className="h-5 w-5" /></button>
            <nav aria-label={t('common.breadcrumb')} className="flex min-w-0 flex-1 items-center gap-1.5 text-[13px]">
              {crumbs.map((c, i) => (
                <span key={i} className="flex min-w-0 items-center gap-1.5">
                  {i > 0 && <ChevronRight className="h-3.5 w-3.5 shrink-0 text-ink-500" />}
                  {c.to && i < crumbs.length - 1
                    ? <Link to={c.to} className="truncate text-ink-400 transition-colors hover:text-ink-100">{c.label}</Link>
                    : <span className={clsx('truncate', i === crumbs.length - 1 ? 'font-medium text-ink-100' : 'text-ink-400')}>{c.label}</span>}
                </span>
              ))}
            </nav>
            <button onClick={() => palette.show()} aria-label={t('palette.open')} className="rounded-md p-2 text-ink-400 hover:bg-ink-750 hover:text-ink-100 lg:hidden"><Search className="h-5 w-5" /></button>
            <AccountMenu onLogout={logout} />
          </header>

          <main key={loc.pathname.split('/').slice(0, 3).join('/')} className="min-w-0 flex-1 px-4 pb-16 pt-6 sm:px-6 lg:px-8 lg:pt-8">
            <div className="mx-auto max-w-[1280px] animate-fade-in"><Outlet /></div>
          </main>
        </div>
        <CommandPalette {...palette} onLogout={logout} />
      </div>
    </Frame.Provider>
  );
}
