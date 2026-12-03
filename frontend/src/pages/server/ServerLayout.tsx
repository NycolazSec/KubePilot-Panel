import clsx from 'clsx';
import { Activity, ArrowLeft, Bell, CalendarClock, ChartLine, Gamepad2, Puzzle, Copy, Database, Folder, History, Network as NetIcon, Settings, SquareTerminal, Users, Wrench } from 'lucide-react';
import { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import { Link, NavLink, Outlet, useLocation, useParams } from 'react-router-dom';
import { get, Server, State } from '../../api';
import PowerButtons from '../../components/PowerButtons';
import { Badge, ErrorBox, Loading, StatusDot, StatusPill, useUI } from '../../components/ui';
import { SideLink, SideSection, useBreadcrumb, useFrame } from '../../components/Layout';
import { statusLabel } from '../../lib/format';
import { copy, duration } from '../../lib/format';
import TemplateIcon from '../../components/TemplateIcon';
import { CrashBanner } from './Diagnosis';
import { lang, t } from '../../i18n';

type LineListener = (line: string | null) => void; // null = reset (history reloaded)

export class ConsoleBus {
  lines: string[] = [];
  private listeners = new Set<LineListener>();
  push(line: string) {
    this.lines.push(line);
    if (this.lines.length > 3000) this.lines.splice(0, this.lines.length - 3000);
    this.listeners.forEach((l) => l(line));
  }
  reset(lines: string[]) {
    this.lines = lines.slice(-3000);
    this.listeners.forEach((l) => l(null));
  }
  on(l: LineListener) {
    this.listeners.add(l);
    return () => { this.listeners.delete(l); };
  }
}

type Ctx = {
  server: Server;
  reload: () => Promise<void>;
  state: State;
  disk: number;
  bus: ConsoleBus;
  connected: boolean;
  send: (type: 'command' | 'power', data: string) => boolean;
  can: (p: string) => boolean;
};
const ServerCtx = createContext<Ctx>(null!);
export const useServer = () => useContext(ServerCtx);

type Tab = { to: string; label: string; icon: typeof Folder; perm: string; group: 'manage' | 'data' | 'config' | 'access' };
const groups: { id: Tab['group']; label: () => string }[] = [
  { id: 'manage', label: () => t('server.group.manage') },
  { id: 'data', label: () => t('server.group.data') },
  { id: 'config', label: () => t('server.group.config') },
  { id: 'access', label: () => t('server.group.access') },
];

export default function ServerLayout() {
  const { id } = useParams();
  const { slot } = useFrame();
  const loc = useLocation();
  const { toast } = useUI();
  const [server, setServer] = useState<Server | null>(null);
  const [error, setError] = useState('');
  const [state, setState] = useState<State | null>(null);
  const [disk, setDisk] = useState(0);
  const [connected, setConnected] = useState(false);
  const bus = useRef(new ConsoleBus()).current;
  const ws = useRef<WebSocket | null>(null);
  const [, setTick] = useState(0);

  const reload = useCallback(async () => {
    try {
      const s = await get<Server>(`/servers/${id}`);
      setServer(s);
      setState((prev) => prev ?? s.state);
      setDisk((d) => d || s.diskUsed);
    } catch (e: any) {
      setError(e.message);
    }
  }, [id]);

  useEffect(() => { reload(); }, [reload]);

  // uptime ticker
  useEffect(() => {
    const t = setInterval(() => setTick((x) => x + 1), 1000);
    return () => clearInterval(t);
  }, []);

  const canConsole = !!server?.permissions.includes('console');

  // WebSocket with auto-reconnect
  useEffect(() => {
    if (!server || !canConsole) return;
    let closed = false;
    let retry = 0;
    let timer: ReturnType<typeof setTimeout>;
    const connect = () => {
      const proto = location.protocol === 'https:' ? 'wss' : 'ws';
      const sock = new WebSocket(`${proto}://${location.host}/api/servers/${server.id}/ws?lang=${lang}`);
      ws.current = sock;
      sock.onopen = () => { retry = 0; setConnected(true); };
      sock.onmessage = (ev) => {
        const m = JSON.parse(ev.data);
        switch (m.type) {
          case 'history': bus.reset(m.lines || []); break;
          case 'line': bus.push(m.data); break;
          case 'status': case 'stats':
            if (m.state) setState(m.state);
            if (m.disk !== undefined) setDisk(m.disk);
            break;
          case 'error': toast(m.data, 'err'); break;
        }
      };
      sock.onclose = () => {
        setConnected(false);
        if (closed) return;
        retry++;
        timer = setTimeout(connect, Math.min(10000, 500 * 2 ** retry));
      };
    };
    connect();
    return () => { closed = true; clearTimeout(timer); ws.current?.close(); };
  }, [server?.id, canConsole, bus, toast]);

  // without console permission, poll the state
  useEffect(() => {
    if (!server || canConsole) return;
    const t = setInterval(async () => {
      try {
        const s = await get<Server>(`/servers/${server.id}`);
        setState(s.state);
        setDisk(s.diskUsed);
      } catch { /* ignore */ }
    }, 5000);
    return () => clearInterval(t);
  }, [server?.id, canConsole]);

  const send = useCallback((type: 'command' | 'power', data: string) => {
    if (ws.current?.readyState !== WebSocket.OPEN) return false;
    ws.current.send(JSON.stringify({ type, data }));
    return true;
  }, []);

  const tabs: Tab[] = !server ? [] : ([
    { to: '', label: t('tab.console'), icon: SquareTerminal, perm: 'console', group: 'manage' },
    { to: 'stats', label: t('tab.stats'), icon: ChartLine, perm: '', group: 'manage' },
    ...(server.features?.some((f) => f.startsWith('minecraft')) ? [{ to: 'players', label: t('tab.players'), icon: Gamepad2, perm: 'console', group: 'manage' } as Tab] : []),
    ...(server.features?.includes('minecraft-java') ? [{ to: 'plugins', label: t('tab.plugins'), icon: Puzzle, perm: 'files', group: 'manage' } as Tab] : []),
    { to: 'files', label: t('tab.files'), icon: Folder, perm: 'files', group: 'data' },
    { to: 'backups', label: t('tab.backups'), icon: History, perm: 'backups', group: 'data' },
    { to: 'databases', label: t('tab.databases'), icon: Database, perm: 'databases', group: 'data' },
    { to: 'startup', label: t('tab.startup'), icon: Wrench, perm: 'startup', group: 'config' },
    { to: 'network', label: t('tab.network'), icon: NetIcon, perm: 'network', group: 'config' },
    { to: 'schedules', label: t('tab.schedules'), icon: CalendarClock, perm: 'schedules', group: 'config' },
    { to: 'alerts', label: t('tab.alerts'), icon: Bell, perm: '', group: 'config' },
    { to: 'settings', label: t('tab.settings'), icon: Settings, perm: 'settings', group: 'config' },
    { to: 'users', label: t('tab.users'), icon: Users, perm: 'users', group: 'access' },
    { to: 'activity', label: t('tab.activity'), icon: Activity, perm: 'activity', group: 'access' },
  ] as Tab[]).filter((tab) => !tab.perm || server.permissions.includes(tab.perm));
  const sub = loc.pathname.replace(/^\/server\/[^/]+\/?/, '').split('/')[0];
  const current = tabs.find((tab) => tab.to === sub);
  useBreadcrumb(server ? [{ label: t('nav.servers'), to: '/' }, { label: server.name, to: `/server/${server.id}` }, ...(current ? [{ label: current.label }] : [])] : [{ label: t('nav.servers'), to: '/' }]);

  const base = `/server/${id}`;
  const sideNav = slot && createPortal(
    <nav className="space-y-4">
      <Link to="/" className="-mb-1 flex h-8 items-center gap-2 rounded-md px-3 text-[13px] text-white/50 transition-colors hover:text-white"><ArrowLeft className="h-4 w-4" />{t('server.allServers')}</Link>
      {server && state && (
        <div className="flex items-center gap-3 rounded-lg border border-white/[.08] bg-white/[.03] px-3 py-2">
          <TemplateIcon slug={server.templateSlug} size="sm" tone="nav" />
          <div className="min-w-0 leading-tight">
            <p className="truncate text-[13px] font-semibold text-white">{server.name}</p>
            <p className="mt-0.5 flex items-center gap-1.5 text-[11px] text-white/50"><StatusDot status={server.suspended ? 'crashed' : state.status} className="!h-1.5 !w-1.5" />{server.suspended ? t('server.suspended') : statusLabel[state.status]}</p>
          </div>
        </div>
      )}
      {groups.map((g) => {
        const items = tabs.filter((tab) => tab.group === g.id);
        return items.length > 0 && (
          <SideSection key={g.id} label={g.label()}>
            {items.map((tab) => <SideLink key={tab.to} to={tab.to ? `${base}/${tab.to}` : base} end={tab.to === ''} icon={tab.icon} label={tab.label} />)}
          </SideSection>
        );
      })}
    </nav>, slot);

  if (error) return <>{sideNav}<ErrorBox error={error} /></>;
  if (!server || !state) return <>{sideNav}<Loading /></>;

  const can = (p: string) => server.permissions.includes(p);

  const uptime = state.status === 'running' && state.startedAt ? duration(Date.now() / 1000 - state.startedAt) : null;

  return (
    <ServerCtx.Provider value={{ server, reload, state, disk, bus, connected, send, can }}>
      {sideNav}
      <div className="mb-6 flex flex-wrap items-center justify-between gap-4">
        <div className="flex min-w-0 items-center gap-3.5">
          <TemplateIcon slug={server.templateSlug} size="lg" />
          <div className="min-w-0">
            <div className="flex flex-wrap items-center gap-2.5">
              <h1 className="truncate text-[22px] font-semibold leading-tight tracking-tight">{server.name}</h1>
              {server.suspended ? <Badge color="red">{t('server.suspended')}</Badge> : <StatusPill status={state.status} />}
            </div>
            <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-ink-400">
              <span>{server.template}</span>
              {server.address && <>
                <span className="text-ink-600">•</span>
                <button onClick={async () => { await copy(server.address); toast(t('common.addressCopied')); }} className="inline-flex items-center gap-1 font-mono text-ink-300 hover:text-ink-100" title={t('server.copyAddress')}>
                  {server.address}<Copy className="h-3 w-3" />
                </button>
              </>}
              {uptime && <><span className="text-ink-600">•</span><span className="tabular-nums">{t('server.onlineFor', { duration: uptime })}</span></>}
              <span className="text-ink-600">•</span>
              <span className="font-mono text-ink-500">{server.id}</span>
            </div>
          </div>
        </div>
        {can('power') && !server.suspended && <PowerButtons id={server.id} status={state.status} />}
      </div>
      <CrashBanner />
      {state.installError && state.status === 'offline' && (
        <div className="mb-4 rounded-md border border-red-500/30 bg-red-500/[.07] px-3 py-2 text-xs text-red-200">{t('server.installFailed')}</div>
      )}
      {/* small screens: the sections as a strip (the sidebar is folded away) */}
      <nav className="-mx-4 mb-5 flex gap-1 overflow-x-auto border-b border-ink-700 px-4 sm:-mx-6 sm:px-6 lg:hidden">
        {tabs.map((tab) => (
          <NavLink key={tab.to} to={tab.to} end={tab.to === ''}
            className={({ isActive }) => clsx('-mb-px flex h-10 shrink-0 items-center gap-2 border-b-2 px-2 text-[13px] font-medium transition-colors',
              isActive ? 'border-brand-500 text-ink-100' : 'border-transparent text-ink-400 hover:text-ink-200')}>
            <tab.icon className="h-4 w-4" /> {tab.label}
          </NavLink>
        ))}
      </nav>
      <div className="animate-fade-in"><Outlet /></div>
    </ServerCtx.Provider>
  );
}
