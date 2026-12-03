import clsx from 'clsx';
import { Bell, CheckCircle2, Mail, Send, Trash2, TriangleAlert } from 'lucide-react';
import { useEffect, useState } from 'react';
import { AlertEvent, AlertSettings, get, post, put } from '../api';
import { t } from '../i18n';
import { ago } from '../lib/format';
import { Button, Card, ErrorBox, Loading, Toggle, useUI } from './ui';

// Alerts of a server (base = /servers/<id>/alerts) or of the administrators (base = /admin/alerts):
// a Discord webhook, the events, and the viewer's own emails. Backend: alerts.go.

const eventText: Record<AlertEvent, () => [string, string]> = {
  crash: () => [t('alerts.ev.crash'), t('alerts.ev.crashHint')],
  recovered: () => [t('alerts.ev.recovered'), t('alerts.ev.recoveredHint')],
  disk: () => [t('alerts.ev.disk'), t('alerts.ev.diskHint')],
  attack: () => [t('alerts.ev.attack'), t('alerts.ev.attackHint')],
  node: () => [t('alerts.ev.node'), t('alerts.ev.nodeHint')],
  exposure: () => [t('alerts.ev.exposure'), t('alerts.ev.exposureHint')],
};

export default function AlertsForm({ base, admin }: { base: string; admin?: boolean }) {
  const { toast, confirm } = useUI();
  const [s, setS] = useState<AlertSettings | null>(null);
  const [error, setError] = useState('');
  const [hook, setHook] = useState('');
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState('');

  useEffect(() => { get<AlertSettings>(base).then(setS, (e) => setError(e.message)); }, [base]);
  if (error) return <ErrorBox error={error} />;
  if (!s) return <Loading />;

  const run = async (what: string, f: () => Promise<AlertSettings | void>, ok?: string) => {
    setBusy(what);
    try {
      const next = await f();
      if (next) setS(next);
      if (ok) toast(ok);
    } catch (e: any) { toast(e.message, 'err'); } finally { setBusy(''); }
  };
  const saveHook = () => run('hook', async () => {
    const next = await put<AlertSettings>(base, { webhook: hook });
    setHook(''); setEditing(false);
    return next;
  }, t('alerts.webhookSaved'));
  const removeHook = async () => {
    if (!(await confirm({ title: t('alerts.removeTitle'), body: t('alerts.removeBody'), confirm: t('common.delete'), danger: true }))) return;
    run('remove', () => put<AlertSettings>(base, { webhook: '' }), t('alerts.webhookRemoved'));
  };
  const toggle = (ev: AlertEvent, on: boolean) =>
    run('ev', () => put<AlertSettings>(base, { events: on ? [...s.events, ev] : s.events.filter((e) => e !== ev) }));
  const email = (on: boolean) => run('email', () => put<AlertSettings>(`${base}/email`, { on }));
  const test = () => run('test', async () => {
    const r = await post<{ discord?: string; email?: string }>(`${base}/test`);
    const failed = [r.discord, r.email].filter(Boolean);
    if (failed.length) toast(failed.join(' — '), 'err');
    else toast(t('alerts.testSent'));
    setS(await get<AlertSettings>(base));
  });
  const showInput = s.canEdit && (!s.webhook || editing);

  return (
    <div className="space-y-5">
      <Card title={<span className="inline-flex items-center gap-2"><Bell className="h-4 w-4 text-brand-400" />{t('alerts.discord')}</span>}
        description={admin ? t('alerts.discordAdminHint') : t('alerts.discordHint')}
        actions={s.canEdit && (s.webhook || s.emailed) ? (
          <Button size="sm" icon={<Send className="h-3.5 w-3.5" />} loading={busy === 'test'} onClick={test}>{t('alerts.test')}</Button>
        ) : undefined}>
        {s.webhook && !editing && (
          <div className="flex flex-wrap items-center justify-between gap-3 rounded-md border border-ink-700 bg-ink-900/60 px-3 py-2.5">
            <div className="flex min-w-0 items-center gap-2.5 text-[13px]">
              <CheckCircle2 className="h-4 w-4 shrink-0 text-emerald-400" />
              <span className="text-ink-200">{t('alerts.connected')}</span>
              <code className="truncate font-mono text-xs text-ink-400">ID {s.webhook}</code>
            </div>
            {s.canEdit && (
              <div className="flex gap-2">
                <Button size="sm" variant="ghost" onClick={() => setEditing(true)}>{t('alerts.replace')}</Button>
                <Button size="sm" variant="ghost" icon={<Trash2 className="h-3.5 w-3.5" />} loading={busy === 'remove'} onClick={removeHook}>{t('common.delete')}</Button>
              </div>
            )}
          </div>
        )}
        {showInput && (
          <form className="flex flex-col gap-2 sm:flex-row" onSubmit={(e) => { e.preventDefault(); saveHook(); }}>
            <input className="input flex-1 font-mono text-xs" type="password" autoComplete="off" spellCheck={false} value={hook} onChange={(e) => setHook(e.target.value)}
              placeholder="https://discord.com/api/webhooks/…" aria-label={t('alerts.webhookUrl')} />
            <div className="flex gap-2">
              {editing && <Button variant="ghost" onClick={() => { setEditing(false); setHook(''); }}>{t('common.cancel')}</Button>}
              <Button type="submit" variant="primary" disabled={!hook.trim()} loading={busy === 'hook'}>{t('common.save')}</Button>
            </div>
          </form>
        )}
        {showInput && <p className="mt-2 text-xs text-ink-400">{t('alerts.webhookHow')}</p>}
        {!s.webhook && !s.canEdit && <p className="text-[13px] text-ink-400">{t('alerts.noWebhook')}</p>}
        {s.webhook && (s.lastError ? (
          <p className="mt-3 flex items-start gap-2 text-xs text-red-300"><TriangleAlert className="mt-px h-3.5 w-3.5 shrink-0" />{s.lastError}</p>
        ) : s.lastSent > 0 && (
          <p className="mt-3 text-xs text-ink-400">{t('alerts.lastSent', { when: ago(s.lastSent) })}</p>
        ))}
      </Card>

      <Card title={t('alerts.events')} description={admin ? t('alerts.eventsAdminHint') : t('alerts.eventsHint')}>
        <fieldset disabled={!s.canEdit || busy === 'ev'} className={clsx('divide-y divide-ink-700/70', !s.canEdit && 'opacity-70')}>
          {s.available.map((ev) => {
            const [label, hint] = eventText[ev]();
            return (
              <div key={ev} className="flex items-start justify-between gap-6 py-3 first:pt-0 last:pb-0">
                <div className="min-w-0">
                  <p className="text-[13px] font-medium text-ink-100">{label}</p>
                  <p className="mt-0.5 text-xs text-ink-400">{hint}{(ev === 'attack' || ev === 'exposure') && !s.shield && <> {t('alerts.needsShield')}</>}</p>
                </div>
                <Toggle checked={s.events.includes(ev)} onChange={(on) => toggle(ev, on)} />
              </div>
            );
          })}
        </fieldset>
      </Card>

      <Card title={<span className="inline-flex items-center gap-2"><Mail className="h-4 w-4 text-brand-400" />{t('alerts.email')}</span>}
        description={admin ? t('alerts.emailAdminHint') : t('alerts.emailHint')}>
        <fieldset disabled={!s.mail || busy === 'email'} className={clsx(!s.mail && 'opacity-60')}>
          <Toggle checked={s.emailed} onChange={email} label={t('alerts.emailMe', { email: s.email })} />
        </fieldset>
        {!s.mail && <p className="mt-2 text-xs text-ink-400">{t('alerts.noMail')}</p>}
      </Card>
    </div>
  );
}
