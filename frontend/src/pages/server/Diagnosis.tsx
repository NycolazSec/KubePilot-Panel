import clsx from 'clsx';
import { ArrowRight, ExternalLink, OctagonAlert, RefreshCw, Stethoscope, TriangleAlert } from 'lucide-react';
import { useCallback, useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { Diagnosis, DiagFinding, get } from '../../api';
import { Badge, Button, Empty, ErrorBox, Loading, Modal } from '../../components/ui';
import { t } from '../../i18n';
import { useAuth } from '../../main';
import { useServer } from './ServerLayout';

// Crash diagnosis: what the panel recognises in the server's last console lines, and how to fix it.
// Everything is computed by the panel itself, offline (backend/diagnose.go).

const tabs = {
  startup: { perm: 'startup', label: () => t('tab.startup') },
  files: { perm: 'files', label: () => t('tab.files') },
  plugins: { perm: 'files', label: () => t('tab.plugins') },
  network: { perm: 'network', label: () => t('tab.network') },
  backups: { perm: 'backups', label: () => t('tab.backups') },
} as Record<string, { perm: string; label: () => string } | undefined>;

function FixLink({ tab }: { tab?: string }) {
  const { server, can } = useServer();
  const { me } = useAuth();
  if (!tab) return null;
  const cls = 'inline-flex items-center gap-1 text-xs font-medium text-brand-300 hover:text-brand-200';
  if (tab === 'discord') {
    return <a className={cls} href="https://discord.com/developers/applications" target="_blank" rel="noreferrer">{t('diag.discordPortal')}<ExternalLink className="h-3 w-3" /></a>;
  }
  if (tab === 'limits') {
    return me?.user.isAdmin ? <Link className={cls} to="/admin/servers">{t('diag.limits')}<ArrowRight className="h-3 w-3" /></Link> : null;
  }
  const to = tab === 'plugins' && !server.features?.includes('minecraft-java') ? 'files' : tab;
  const dest = tabs[to];
  if (!dest || !can(dest.perm)) return null;
  return <Link className={cls} to={`/server/${server.id}/${to}`}>{t('diag.open', { tab: dest.label() })}<ArrowRight className="h-3 w-3" /></Link>;
}

function Finding({ f, onNavigate }: { f: DiagFinding; onNavigate: () => void }) {
  const critical = f.severity === 'critical';
  const Icon = critical ? OctagonAlert : TriangleAlert;
  return (
    <li className="rounded-lg border border-ink-700 bg-ink-900/60 p-4">
      <div className="flex items-start gap-3">
        <Icon className={clsx('mt-0.5 h-4 w-4 shrink-0', critical ? 'text-red-400' : 'text-amber-400')} aria-hidden />
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="text-sm font-semibold text-ink-100">{f.title}</h3>
            <Badge color={critical ? 'red' : 'yellow'}>{critical ? t('diag.critical') : t('diag.warning')}</Badge>
          </div>
          <p className="mt-1 text-[13px] leading-relaxed text-ink-300">{f.cause}</p>
          <p className="mt-2.5 text-2xs font-medium uppercase tracking-wider text-ink-500">{t('diag.fix')}</p>
          <p className="mt-0.5 text-[13px] leading-relaxed text-ink-200">{f.fix}</p>
          {!!f.evidence?.length && (
            <div className="dark mt-3 overflow-x-auto rounded-md border border-ink-700 bg-ink-950 px-3 py-2">
              <p className="mb-1 text-2xs font-medium uppercase tracking-wider text-ink-500">{t('diag.evidence')}</p>
              {f.evidence.map((l, i) => <pre key={i} className="whitespace-pre-wrap break-all font-mono text-[11.5px] leading-5 text-ink-200">{l}</pre>)}
            </div>
          )}
          <div className="mt-3" onClick={onNavigate}><FixLink tab={f.tab} /></div>
        </div>
      </div>
    </li>
  );
}

export function useDiagnosis(id: string) {
  const [data, setData] = useState<Diagnosis | null>(null);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(false);
  const load = useCallback(async () => {
    setLoading(true);
    setError('');
    try { setData(await get<Diagnosis>(`/servers/${id}/diagnosis`)); } catch (e: any) { setError(e.message); } finally { setLoading(false); }
  }, [id]);
  return { data, error, loading, load };
}

export function DiagnosisModal({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { server } = useServer();
  const { data, error, loading, load } = useDiagnosis(server.id);
  useEffect(() => { if (open) load(); }, [open, load]);
  const exit = data?.lastExit;
  return (
    <Modal open={open} onClose={onClose} wide title={<span className="inline-flex items-center gap-2"><Stethoscope className="h-4 w-4 text-brand-400" />{t('diag.title')}</span>}
      footer={<>
        <Button variant="ghost" icon={<RefreshCw className={clsx('h-3.5 w-3.5', loading && 'animate-spin')} />} onClick={load} disabled={loading}>{t('common.refresh')}</Button>
        <Button onClick={onClose}>{t('common.close')}</Button>
      </>}>
      {error ? <ErrorBox error={error} /> : !data ? <Loading /> : (
        <div className="space-y-4">
          <p className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-ink-400">
            {exit && <span>{t('diag.lastExit', { code: String(exit.code), reason: exit.reason || '—' })}</span>}
            {data.restarts > 0 && <span>{t('diag.restarts', { n: String(data.restarts) })}</span>}
            <span>{t('diag.lines', { n: String(data.lines) })}</span>
          </p>
          {data.findings.length ? (
            <ul className="space-y-3">{data.findings.map((f) => <Finding key={f.id + f.title} f={f} onNavigate={onClose} />)}</ul>
          ) : (
            <Empty icon={<Stethoscope className="h-5 w-5" />} title={t('diag.nothing')}>{t('diag.nothingHint')}</Empty>
          )}
          <p className="text-2xs text-ink-500">{t('diag.offline')}</p>
        </div>
      )}
    </Modal>
  );
}

// The crash banner: what Kubernetes says, and the probable cause once the panel has read the logs.
export function CrashBanner() {
  const { server, state, can } = useServer();
  const { data, load } = useDiagnosis(server.id);
  const [open, setOpen] = useState(false);
  const crashed = state.status === 'crashed';
  const allowed = can('console');
  useEffect(() => {
    if (!crashed || !allowed) return;
    const timer = setTimeout(load, 1500); // let the last lines reach the console first
    return () => clearTimeout(timer);
  }, [crashed, allowed, state.restarts, load]);
  if (!state.reason || state.status === 'running') return null;
  const top = crashed ? data?.findings[0] : undefined;
  return (
    <div className={clsx('mb-4 rounded-md border px-3 py-2 text-xs', crashed ? 'border-red-500/30 bg-red-500/[.07] text-red-200' : 'border-amber-500/30 bg-amber-500/[.07] text-amber-200')}>
      {top ? (
        <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
          <div className="min-w-0">
            <p className="font-medium"><span className="opacity-80">{t('diag.probable')}</span> {top.title}</p>
            <p className="mt-0.5 opacity-70">{state.reason}</p>
          </div>
          <Button size="sm" icon={<Stethoscope className="h-3.5 w-3.5" />} onClick={() => setOpen(true)}>{t('diag.details')}</Button>
        </div>
      ) : state.reason}
      {allowed && <DiagnosisModal open={open} onClose={() => setOpen(false)} />}
    </div>
  );
}
