import clsx from 'clsx';
import { ArrowRight, Check, CircleAlert, Loader2, Server as ServerIcon } from 'lucide-react';
import { useCallback, useEffect, useState } from 'react';
import { get, post, TransferInfo, TransferPhase, TransferState } from '../api';
import { t } from '../i18n';
import { bytes, mb } from '../lib/format';
import { Button, ErrorBox, Field, Loading, Modal, useUI } from './ui';

// Move a server to another machine of the cluster (backend: transfer.go).

const steps: TransferPhase[] = ['stopping', 'preparing', 'copying', 'switching', 'starting'];
const stepLabel: Record<TransferPhase, () => string> = {
  stopping: () => t('transfer.step.stopping'),
  preparing: () => t('transfer.step.preparing'),
  copying: () => t('transfer.step.copying'),
  switching: () => t('transfer.step.switching'),
  starting: () => t('transfer.step.starting'),
  done: () => t('transfer.step.done'),
  failed: () => t('transfer.step.failed'),
};

function Progress({ st }: { st: TransferState }) {
  const cur = steps.indexOf(st.phase);
  const pct = st.total > 0 ? Math.min(99, Math.round((st.done / st.total) * 100)) : 0;
  return (
    <div className="space-y-4">
      <p className="flex items-center gap-2 text-[13px] text-ink-300">
        <span className="font-mono">{st.from}</span><ArrowRight className="h-3.5 w-3.5 text-ink-500" /><span className="font-mono text-ink-100">{st.to}</span>
      </p>
      {st.phase !== 'failed' && <ol className="space-y-2.5">
        {steps.map((p, i) => {
          const finished = st.phase === 'done' || (cur >= 0 && i < cur);
          const active = i === cur && st.phase !== 'failed';
          return (
            <li key={p} className="flex items-center gap-3 text-[13px]">
              <span className={clsx('flex h-5 w-5 shrink-0 items-center justify-center rounded-full border',
                finished ? 'border-emerald-500/50 bg-emerald-500/15 text-emerald-300' : active ? 'border-brand-400/60 text-brand-300' : 'border-ink-600 text-ink-500')}>
                {finished ? <Check className="h-3 w-3" /> : active ? <Loader2 className="h-3 w-3 animate-spin" /> : <span className="h-1 w-1 rounded-full bg-current" />}
              </span>
              <span className={clsx(finished || active ? 'text-ink-100' : 'text-ink-400')}>{stepLabel[p]()}</span>
              {p === 'copying' && (active || finished) && st.total > 0 && (
                <span className="ml-auto font-mono text-xs tabular-nums text-ink-400">{bytes(Math.min(st.done, st.total))} / {bytes(st.total)}{active && ` · ${pct} %`}</span>
              )}
            </li>
          );
        })}
      </ol>}
      {st.phase === 'copying' && st.total > 0 && (
        <div className="h-1.5 overflow-hidden rounded-full bg-ink-700" role="progressbar" aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} aria-label={t('transfer.step.copying')}>
          <div className="h-full rounded-full bg-brand-500 transition-[width] duration-500" style={{ width: `${pct}%` }} />
        </div>
      )}
      {st.phase === 'copying' && st.rate > 0 && <p className="-mt-2 text-right text-xs text-ink-400">{t('transfer.rateMax', { rate: String(st.rate) })}</p>}
      {st.phase === 'done' && (
        <p className="flex items-start gap-2 rounded-md border border-emerald-500/30 bg-emerald-500/[.07] px-3 py-2 text-[13px] text-emerald-200">
          <Check className="mt-0.5 h-4 w-4 shrink-0" />{t('transfer.done', { node: st.to, files: String(st.files ?? 0) })}
        </p>
      )}
      {st.phase === 'failed' && <ErrorBox error={st.error || t('transfer.step.failed')} />}
    </div>
  );
}

export default function TransferModal({ server, onClose, onDone }: { server: { id: string; name: string } | null; onClose: () => void; onDone: () => void }) {
  const { toast, confirm } = useUI();
  const [info, setInfo] = useState<TransferInfo | null>(null);
  const [error, setError] = useState('');
  const [to, setTo] = useState('');
  const [busy, setBusy] = useState(false);
  const [rate, setRate] = useState(''); // MB/s, as typed
  const id = server?.id;

  const load = useCallback(async () => {
    if (!id) return;
    try { setInfo(await get<TransferInfo>(`/admin/servers/${id}/transfer`)); } catch (e: any) { setError(e.message); }
  }, [id]);
  useEffect(() => { setInfo(null); setError(''); setTo(''); setRate(''); load(); }, [load]);
  useEffect(() => { if (info && rate === '') setRate(String(info.rate)); }, [info]); // eslint-disable-line react-hooks/exhaustive-deps

  const running = !!info?.state && !info.state.ended;
  useEffect(() => {
    if (!running) return;
    const timer = setInterval(load, 1000);
    return () => clearInterval(timer);
  }, [running, load]);
  useEffect(() => { if (info?.state?.phase === 'done') onDone(); }, [info?.state?.phase]); // eslint-disable-line react-hooks/exhaustive-deps

  const start = async () => {
    if (!id || !to) return;
    const limit = Number(rate);
    if (rate.trim() === '' || !Number.isInteger(limit) || limit < 0 || limit > 1000) { toast(t('transfer.rateInvalid'), 'err'); return; }
    if (!(await confirm({ title: t('transfer.confirmTitle', { name: server!.name, node: to }), body: t('transfer.confirmBody'), confirm: t('transfer.start') }))) return;
    setBusy(true);
    try { await post(`/admin/servers/${id}/transfer`, { node: to, rate: limit }); await load(); } catch (e: any) { toast(e.message, 'err'); } finally { setBusy(false); }
  };

  const showProgress = !!info?.state && (running || info.state.ended! > Date.now() / 1000 - 3600);
  const justDone = showProgress && info?.state?.phase === 'done';
  const choosing = !!info && !running && !justDone;
  return (
    <Modal open={!!server} onClose={onClose} title={t('transfer.title', { name: server?.name ?? '' })}
      footer={choosing ? <>
        <Button variant="ghost" onClick={onClose}>{t('common.close')}</Button>
        <Button variant="primary" disabled={!to} loading={busy} onClick={start}>{to ? t('transfer.to', { node: to }) : t('transfer.start')}</Button>
      </> : <Button variant="ghost" onClick={onClose}>{running ? t('transfer.background') : t('common.close')}</Button>}>
      {error ? <ErrorBox error={error} /> : !info ? <Loading /> : (
        <div className="space-y-5">
          {showProgress && info.state && <Progress st={info.state} />}
          {choosing && (
            <>
              <p className="text-[13px] text-ink-300">{t('transfer.current', { node: info.from || '—' })}</p>
              <div className="space-y-2" role="radiogroup" aria-label={t('transfer.target')}>
                {info.nodes.filter((n) => !n.current).map((n) => (
                  <button key={n.name} type="button" role="radio" aria-checked={to === n.name} disabled={!!n.problem} onClick={() => setTo(n.name)}
                    className={clsx('flex w-full items-center gap-3 rounded-lg border px-3.5 py-3 text-left transition-colors',
                      to === n.name ? 'border-brand-400/70 bg-brand-500/10' : 'border-ink-700 hover:border-ink-500', n.problem && 'cursor-not-allowed opacity-60 hover:border-ink-700')}>
                    <ServerIcon className="h-4 w-4 shrink-0 text-ink-400" />
                    <div className="min-w-0 flex-1">
                      <p className="font-mono text-[13px] text-ink-100">{n.name}</p>
                      <p className={clsx('mt-0.5 text-xs', n.problem ? 'text-amber-300' : 'text-ink-400')}>
                        {n.problem || t('transfer.room', { free: mb(Math.max(n.free, 0)), servers: String(n.servers) })}
                      </p>
                    </div>
                    <span className={clsx('h-4 w-4 shrink-0 rounded-full border', to === n.name ? 'border-[5px] border-brand-400' : 'border-ink-500')} />
                  </button>
                ))}
                {info.nodes.filter((n) => !n.current).length === 0 && <p className="text-[13px] text-ink-400">{t('transfer.noOther')}</p>}
              </div>
              <Field label={t('transfer.rate')} hint={t('transfer.rateHint')}>
                <div className="flex items-center gap-2">
                  <input className="input !w-28" type="number" min={0} max={1000} step={1} inputMode="numeric" value={rate} onChange={(e) => setRate(e.target.value)} />
                  <span className="text-[13px] text-ink-400">{t('transfer.rateUnit')}</span>
                </div>
              </Field>
              <ul className="space-y-1.5 rounded-md border border-ink-700 bg-ink-900/60 px-3.5 py-3 text-xs leading-relaxed text-ink-300">
                <li className="flex gap-2"><CircleAlert className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-400" />{t('transfer.howStop')}</li>
                <li className="flex gap-2"><Check className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-400" />{t('transfer.howVerify')}</li>
                <li className="flex gap-2"><ArrowRight className="mt-0.5 h-3.5 w-3.5 shrink-0 text-ink-400" />{info.hostPorts ? t('transfer.howPorts') : t('transfer.howAddress')}</li>
              </ul>
            </>
          )}
        </div>
      )}
    </Modal>
  );
}
