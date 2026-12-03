import { Check, Lock, LockKeyhole } from 'lucide-react';
import { useState } from 'react';
import { Link } from 'react-router-dom';
import { post, ShieldInfo } from '../api';
import { t } from '../i18n';
import { Badge, Button, Card, useUI } from './ui';

// The firewall rules tcpcat's AI proposes from its draft exposure policy (`tcpcat ai policy`), applied in one click:
// each one closes a port of a machine to the Internet (Admin → Firewall → Closed ports). Backend: closedports.go.

type Row = { node: string; port: number; action: 'close' | 'restrict'; title?: string; closed: boolean; addrs: string[] };

export default function AIProposals({ data, reload }: { data: ShieldInfo; reload: () => void }) {
  const { toast, confirm } = useUI();
  const [busy, setBusy] = useState('');
  // one row per machine and port: closing applies to all its addresses
  const rows: Row[] = [];
  for (const r of data.exposure?.results ?? []) {
    for (const p of r.proposals ?? []) {
      const row = rows.find((x) => x.node === r.node && x.port === p.port);
      if (row) { if (!row.addrs.includes(r.addr)) row.addrs.push(r.addr); if (p.action === 'close') row.action = 'close'; row.title ||= p.title; continue; }
      rows.push({ node: r.node, port: p.port, action: p.action, title: p.title, closed: p.closed, addrs: [r.addr] });
    }
  }
  rows.sort((a, b) => (a.action === b.action ? 0 : a.action === 'close' ? -1 : 1) || a.node.localeCompare(b.node) || a.port - b.port);
  if (!(data.exposure?.results ?? []).some((r) => r.proposals)) return null; // no draft policy yet (agents from before)
  const allow = data.rules.filter((r) => r.action === 'allow').map((r) => r.cidr);
  const who = allow.length ? t('ai.rulesWho', { list: allow.join(', ') }) : t('ai.rulesWhoNone');

  const apply = async (rows: Row[]) => {
    const one = rows.length === 1 ? rows[0] : null;
    const ok = await confirm({
      title: one ? t('ai.rulesConfirm', { port: one.port, node: one.node }) : t('ai.rulesConfirmAll', { n: rows.length }),
      body: <div className="space-y-2"><p>{who}</p>{!one && <p className="font-mono text-xs">{rows.map((r) => `${r.node}:${r.port}`).join(', ')}</p>}<p className="text-xs text-ink-400">{t('ai.rulesUndo')}</p></div>,
      confirm: one ? t('ai.rulesConfirmOne') : t('ai.rulesConfirmMany'),
    });
    if (!ok) return;
    setBusy(one ? `${one.node}:${one.port}` : 'all');
    let done = 0;
    for (const r of rows) {
      try { await post('/admin/firewall/closed', { node: r.node, port: r.port, note: r.title ?? '', source: 'ai' }); done++; } catch (e: any) { toast(`${r.node}:${r.port}: ${e.message}`, 'err'); }
    }
    setBusy('');
    if (done) toast(t('ai.rulesApplied', { n: done }));
    reload();
  };
  const pending = rows.filter((r) => !r.closed && r.action === 'close');

  return (
    <Card title={<span className="flex items-center gap-2"><LockKeyhole className="h-4 w-4 text-brand-300" />{t('ai.rules')}</span>} description={t('ai.rulesHint')}
      actions={pending.length > 1 ? <Button size="sm" variant="primary" loading={busy === 'all'} onClick={() => apply(pending)}>{t('ai.rulesCloseAll', { n: pending.length })}</Button> : undefined}>
      {!rows.length ? <p className="text-[13px] text-emerald-400">{t('ai.rulesNone')}</p> : (
        <ul className="divide-y divide-ink-800 overflow-hidden rounded-md border border-ink-800">
          {rows.map((r) => (
            <li key={`${r.node}:${r.port}`} className="flex flex-wrap items-center gap-x-3 gap-y-1.5 bg-ink-900/40 px-3 py-2.5">
              <span className="w-14 shrink-0 font-mono text-sm text-ink-100">{r.port}</span>
              <Badge color={r.action === 'close' ? 'red' : 'yellow'}>{t(r.action === 'close' ? 'ai.rulesClose' : 'ai.rulesRestrict')}</Badge>
              <span className="min-w-0 flex-1 text-sm text-ink-200">
                {r.title || t('fw.kind.other')}
                <span className="ml-2 font-mono text-xs text-ink-500">{r.node}</span>
              </span>
              {r.closed
                ? <span className="inline-flex items-center gap-1 text-xs text-emerald-400"><Check className="h-3.5 w-3.5" />{t('ai.rulesDone')}</span>
                : <Button size="sm" icon={<Lock className="h-3.5 w-3.5" />} loading={busy === `${r.node}:${r.port}`} disabled={!!busy} onClick={() => apply([r])}>{t('ai.rulesApply')}</Button>}
            </li>
          ))}
        </ul>
      )}
      <p className="mt-3 text-xs text-ink-500">{t('ai.rulesFoot')} <Link to="/admin/firewall" className="text-brand-400 hover:underline">{t('ai.rulesManage')}</Link></p>
    </Card>
  );
}
