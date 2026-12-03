import { Radar, ShieldOff, Sparkles } from 'lucide-react';
import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { get, post, put, ShieldInfo } from '../../api';
import AIProposals from '../../components/AIProposals';
import ExposureResults, { ExposureCounts } from '../../components/ExposureResults';
import { Button, Card, ErrorBox, Loading, Toggle, useLoad, useUI } from '../../components/ui';
import { t } from '../../i18n';
import { dateTime } from '../../lib/format';

const day = 24 * 3600;

function Option({ title, checked, onChange, children }: { title: string; checked: boolean; onChange: (v: boolean) => void; children: React.ReactNode }) {
  return (
    <div className="flex items-start justify-between gap-6 px-4 py-3">
      <div className="min-w-0">
        <p className="text-[13px] font-medium text-ink-100">{title}</p>
        <p className="mt-0.5 max-w-3xl text-xs text-ink-400">{children}</p>
      </div>
      <Toggle checked={checked} onChange={onChange} />
    </div>
  );
}

/** Admin → tcpcat AI: what each machine exposes to the Internet and what tcpcat's AI makes of it, checked every day. */
export default function AdminAI() {
  const { toast } = useUI();
  const { data, error, loading, reload } = useLoad(() => get<ShieldInfo>('/admin/firewall'));
  const [busy, setBusy] = useState(false);
  const exposure = data?.exposure;
  const running = !!exposure?.running;
  useEffect(() => {
    const id = setInterval(() => reload(true), running ? 3000 : 10000);
    return () => clearInterval(id);
  }, [reload, running]);

  if (error) return <ErrorBox error={error} />;
  if (loading || !data) return <Loading />;
  if (!data.available || !exposure) {
    return (
      <Card title={t('nav.ai')}>
        <div className="flex items-start gap-3 text-sm">
          <ShieldOff className="mt-0.5 h-5 w-5 shrink-0 text-ink-400" />
          <div><p className="font-medium text-ink-100">{t('ai.off')}</p><p className="mt-1 max-w-2xl text-ink-400">{t('fw.offHint')}</p></div>
        </div>
      </Card>
    );
  }
  const machines = data.guard?.machines.length ?? 0;
  const s = exposure.summary;
  const run = async () => {
    try { await post('/admin/firewall/audit', {}); reload(true); } catch (e: any) { toast(e.message, 'err'); }
  };
  const setOption = async (opt: { auto?: boolean; deep?: boolean }) => {
    setBusy(true);
    try { await put('/admin/firewall/audit', opt); reload(true); } catch (e: any) { toast(e.message, 'err'); } finally { setBusy(false); }
  };
  return (
    <div className="space-y-5">
      <Card title={<span className="flex items-center gap-2"><Sparkles className="h-4 w-4 text-brand-300" />{t('ai.summary')}</span>}
        description={s.at ? t('ai.lastCheck', { date: dateTime(s.at) }) : t('fw.auditNone')}
        actions={<Button size="sm" variant="primary" icon={<Radar className="h-3.5 w-3.5" />} loading={running} disabled={machines < 2} onClick={run}>{running ? t('fw.auditRunning') : t('ai.run')}</Button>}>
        {machines < 2 ? <p className="max-w-3xl text-[13px] text-ink-400">{t('fw.auditOneMachine')}</p> : (
          <>
            <ExposureCounts fix={s.fix} review={s.review} ok={s.ok} />
            <div className="mt-5 divide-y divide-ink-700 rounded-md border border-ink-700 bg-ink-900">
              <Option title={t('ai.daily')} checked={exposure.auto} onChange={(auto) => { if (!busy) void setOption({ auto }); }}>
                {exposure.auto ? (s.at ? t('ai.dailyNext', { date: dateTime(s.at + day) }) : t('ai.dailySoon')) : t('ai.dailyOff')}{' '}
                {t('ai.alertHint')} <Link to="/admin/settings" className="text-brand-400 hover:underline">{t('ai.alertLink')}</Link>
              </Option>
              <Option title={t('ai.deep')} checked={exposure.deep} onChange={(deep) => { if (!busy) void setOption({ deep }); }}>
                {exposure.deep ? t('ai.deepOn') : t('ai.deepOff')}
              </Option>
            </div>
          </>
        )}
      </Card>
      <AIProposals data={data} reload={() => reload(true)} />
      <Card title={<span className="flex items-center gap-2"><Radar className="h-4 w-4 text-brand-300" />{t('fw.exposure')}</span>} description={t('fw.auditHint')}>
        <ExposureResults results={exposure.results} running={running} />
      </Card>
    </div>
  );
}
