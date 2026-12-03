import { AlertTriangle, Check, ChevronRight, Info, ListOrdered, Radar, ScanSearch, Sparkles, X } from 'lucide-react';
import { useState } from 'react';
import { AICheck, AIFinding, AISeverity, ExposedKind, ExposedPort, ExposureResult } from '../api';
import { t } from '../i18n';
import { dateTime } from '../lib/format';
import { Badge, Empty, Loading } from './ui';
import clsx from 'clsx';

// What each machine exposes to the Internet, port by port, with tcpcat's AI verdicts (Admin → tcpcat AI).
// Backend: exposure.go.

const kindColor: Record<ExposedKind, 'green' | 'gray' | 'red' | 'yellow' | 'blue'> = {
  game: 'green', panel: 'green', sftp: 'blue', ssh: 'gray', cluster: 'red', other: 'yellow',
};

export default function ExposureResults({ results, running }: { results: ExposureResult[]; running: boolean }) {
  if (!results.length) {
    return running ? <Loading label={t('fw.auditRunning')} /> : <Empty icon={<Radar className="h-6 w-6" />} title={t('fw.auditNone')}>{t('fw.auditNoneHint')}</Empty>;
  }
  return (
    <div className="space-y-3">
      {results.map((r) => (
        <div key={r.from + r.addr} className="rounded-md border border-ink-700 px-4 py-3">
          <div className="flex flex-wrap items-baseline justify-between gap-2">
            <div className="min-w-0 text-sm"><span className="font-mono text-ink-100">{r.node}</span> <span className="font-mono text-ink-400">{r.addr}</span></div>
            <div className="text-xs text-ink-500">{t('fw.auditFrom', { node: r.from, date: dateTime(r.at), probed: r.probed })}</div>
          </div>
          {r.error ? <p className="mt-2 text-sm text-red-400">{r.error}</p> : (
            <>
              {!!r.story?.length && (
                <div className="mt-2 flex gap-2 text-xs text-ink-400">
                  <Sparkles className="mt-0.5 h-3.5 w-3.5 shrink-0 text-brand-300" />
                  <div className="space-y-0.5">{r.story.map((l, i) => <p key={i}>{l}</p>)}</div>
                </div>
              )}
              {r.deep && <DeepReport r={r} />}
              {r.open.length === 0 ? <p className="mt-2 text-sm text-ink-400">{t('fw.auditNothing')}</p> : (
                <ul className="mt-3 divide-y divide-ink-800 overflow-hidden rounded-md border border-ink-800">
                  {[...r.open].sort(byVerdict).map((p) => <ExposedPortRow key={p.port} p={p} />)}
                </ul>
              )}
              <p className={clsx('mt-2 text-xs', r.problems ? 'text-red-400' : r.review ? 'text-amber-300' : 'text-emerald-400')}>
                {r.problems ? t('fw.auditProblems', { n: r.problems }) : r.review ? t('fw.auditReview', { n: r.review }) : t('fw.auditClean')}
              </p>
            </>
          )}
        </div>
      ))}
      <p className="text-xs text-ink-500">{t('fw.aiCredit')}</p>
    </div>
  );
}

const verdictRank = { fix: 0, review: 1, ok: 2 };
const byVerdict = (a: ExposedPort, b: ExposedPort) =>
  (a.ai ? verdictRank[a.ai.verdict] : a.kind === 'cluster' ? 0 : 1) - (b.ai ? verdictRank[b.ai.verdict] : b.kind === 'cluster' ? 0 : 1) || a.port - b.port;

const verdictColor: Record<AIFinding['verdict'], 'red' | 'yellow' | 'green'> = { fix: 'red', review: 'yellow', ok: 'green' };

/** One open port: what the panel knows it is, and what tcpcat's AI says about it (click for why, fix and evidence). */
function ExposedPortRow({ p }: { p: ExposedPort }) {
  const [open, setOpen] = useState(false);
  const ai = p.ai;
  const more = !!ai && !!(ai.why || ai.fix || ai.evidence?.length || ai.checks?.length);
  return (
    <li className="bg-ink-900/40">
      <button type="button" disabled={!more} onClick={() => setOpen(!open)} aria-expanded={more ? open : undefined}
        className={clsx('flex w-full items-start gap-3 px-3 py-2 text-left', more && 'hover:bg-ink-800/50')}>
        <ChevronRight className={clsx('mt-0.5 h-4 w-4 shrink-0 text-ink-500 transition-transform', open && 'rotate-90', !more && 'invisible')} />
        <span className="w-14 shrink-0 font-mono text-sm text-ink-100">{p.port}</span>
        <span className="flex min-w-0 flex-1 flex-col gap-1 sm:flex-row sm:items-center sm:gap-2">
          <span className="flex shrink-0 flex-wrap gap-1.5">
            <Badge color={kindColor[p.kind]}>{t(`fw.kind.${p.kind}` as any)}</Badge>
            {ai && <Badge color={verdictColor[ai.verdict]}>{t(`fw.ai.${ai.verdict}` as any)}{ai.verdict !== 'ok' && ` · ${t(`fw.ai.sev.${ai.severity}` as any)}`}</Badge>}
          </span>
          {ai && <span className="min-w-0 text-sm text-ink-200">{ai.title}</span>}
        </span>
      </button>
      {open && ai && (
        <div className="space-y-2 border-t border-ink-800 px-3 py-3 pl-[5.75rem] text-[13px]">
          {ai.service && <p className="text-ink-400"><span className="text-ink-500">{t('fw.ai.service')} </span>{ai.service}</p>}
          {ai.why && <p className="text-ink-300"><span className="font-medium text-ink-100">{t('fw.ai.why')} </span>{ai.why}</p>}
          {ai.fix && <p className="text-ink-300"><span className="font-medium text-ink-100">{t('fw.ai.fix')} </span>{ai.fix}</p>}
          {!!ai.evidence?.length && (
            <div>
              <p className="font-medium text-ink-100">{t('fw.ai.evidence')}</p>
              <ul className="mt-1 list-disc space-y-0.5 pl-5 text-xs text-ink-400">{ai.evidence.map((e, i) => <li key={i}>{e}</li>)}</ul>
            </div>
          )}
          {!!ai.checks?.length && (
            <div>
              <p className="font-medium text-ink-100">{t('ai.checks')}</p>
              <ul className="mt-1 space-y-0.5 text-xs">{ai.checks.map((c, i) => <CheckLine key={i} c={c} />)}</ul>
            </div>
          )}
        </div>
      )}
    </li>
  );
}

const checkIcon: Record<AICheck['kind'], [React.ReactNode, string]> = {
  ok: [<Check key="ok" />, 'text-emerald-400'], note: [<Info key="note" />, 'text-ink-400'],
  warn: [<AlertTriangle key="warn" />, 'text-amber-400'], bad: [<X key="bad" />, 'text-red-400'],
};

function CheckLine({ c }: { c: AICheck }) {
  const [icon, color] = checkIcon[c.kind] ?? checkIcon.note;
  return <li className="flex gap-1.5 text-ink-300"><span className={clsx('mt-px shrink-0 [&_svg]:h-3.5 [&_svg]:w-3.5', color)}>{icon}</span><span>{c.text}</span></li>;
}

const sevColor: Record<AISeverity, 'red' | 'yellow' | 'gray' | 'blue'> = { critical: 'red', high: 'red', medium: 'yellow', low: 'gray', info: 'blue' };

/** The deep analysis of one address: what the machine is, what is done right, and what to do, in order. */
function DeepReport({ r }: { r: ExposureResult }) {
  return (
    <div className="mt-3 space-y-3 rounded-md border border-brand-400/25 bg-brand-400/[.04] px-3 py-2.5 text-[13px]">
      {!!r.profile?.length && (
        <div className="flex gap-2">
          <ScanSearch className="mt-0.5 h-3.5 w-3.5 shrink-0 text-brand-300" />
          <div><p className="text-xs font-medium text-ink-100">{t('ai.profile')}</p>{r.profile.map((l, i) => <p key={i} className="text-ink-300">{l}</p>)}</div>
        </div>
      )}
      {!!r.plan?.length && (
        <div className="flex gap-2">
          <ListOrdered className="mt-0.5 h-3.5 w-3.5 shrink-0 text-brand-300" />
          <div className="min-w-0">
            <p className="text-xs font-medium text-ink-100">{t('ai.plan')}</p>
            <ol className="mt-1 space-y-1">
              {r.plan.map((s, i) => (
                <li key={i} className="flex gap-2 text-ink-300">
                  <span className="w-4 shrink-0 text-right tabular-nums text-ink-500">{i + 1}.</span>
                  <span className="min-w-0"><Badge color={sevColor[s.severity]}>{t(`fw.ai.sev.${s.severity}` as any)}</Badge> <span className="font-mono text-xs text-ink-400">{s.where}</span> {s.text}</span>
                </li>
              ))}
            </ol>
          </div>
        </div>
      )}
      {!!r.good?.length && (
        <div className="flex gap-2">
          <Check className="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-400" />
          <div><p className="text-xs font-medium text-ink-100">{t('ai.good')}</p>{r.good.map((l, i) => <p key={i} className="text-ink-300">{l}</p>)}</div>
        </div>
      )}
    </div>
  );
}

/** The latest check in three numbers: to fix, to review, as expected. */
export function ExposureCounts({ fix, review, ok }: { fix: number; review: number; ok: number }) {
  const items = [
    { n: fix, label: t('ai.fix'), on: 'text-red-400' },
    { n: review, label: t('ai.review'), on: 'text-amber-300' },
    { n: ok, label: t('ai.ok'), on: 'text-emerald-400' },
  ];
  return (
    <div className="grid grid-cols-3 gap-3">
      {items.map((i) => (
        <div key={i.label} className="rounded-md border border-ink-700 bg-ink-900 px-3 py-2.5">
          <div className="text-2xs font-medium uppercase tracking-wider text-ink-400">{i.label}</div>
          <div className={clsx('mt-1 text-lg font-semibold tabular-nums', i.n > 0 ? i.on : 'text-ink-500')}>{i.n}</div>
        </div>
      ))}
    </div>
  );
}
