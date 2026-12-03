import { Activity, ChartLine, Cpu, Gamepad2, HardDrive, MemoryStick, Table } from 'lucide-react';
import { useEffect, useState } from 'react';
import { get } from '../../api';
import TimeChart from '../../components/TimeChart';
import { Button, Card, Empty, ErrorBox, Loading, Tabs, useLoad } from '../../components/ui';
import { locale, t } from '../../i18n';
import { bytes, cpuPct } from '../../lib/format';
import { useServer } from './ServerLayout';

type Range = '1h' | '6h' | '24h' | '7d';
interface Point { t: number; cpu: number; cpuMax: number; mem: number; memMax: number; disk: number; players: number; minutes: number }
interface StatsData {
  range: Range; from: number; to: number; bucket: number; points: Point[];
  summary: { cpuAvg: number; cpuPeak: number; memAvg: number; memPeak: number; playersPeak: number; uptime: number };
  limits: { cpu: number; mem: number; disk: number };
}

const pct = (v: number) => `${v >= 10 || v === 0 ? v.toFixed(0) : v.toFixed(1)} %`;

/** Server → Statistics: CPU, memory, disk and players over the last hour, 6 hours, day or week. */
export default function Stats() {
  const { server } = useServer();
  const [range, setRange] = useState<Range>('24h');
  const [table, setTable] = useState(false);
  const { data, error, loading, reload } = useLoad(() => get<StatsData>(`/servers/${server.id}/stats?range=${range}`), [server.id, range]);
  useEffect(() => {
    const id = setInterval(() => reload(true), 60_000);
    return () => clearInterval(id);
  }, [reload]);

  if (error) return <ErrorBox error={error} />;
  if (loading && !data) return <Loading />;
  if (!data) return null;

  const lim = data.limits;
  const cpu = (m: number) => cpuPct(m, lim.cpu);
  const pts = data.points;
  const hasPlayers = data.summary.playersPeak >= 0;
  const s = data.summary;
  const common = { from: data.from, to: data.to, bucket: data.bucket };
  const time = (ts: number) => new Date(ts * 1000).toLocaleString(locale, { weekday: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });

  return (
    <div className="space-y-5">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <Tabs value={range} onChange={setRange} items={(['1h', '6h', '24h', '7d'] as Range[]).map((r) => ({ id: r, label: t(`stats.range.${r}` as any) }))} />
        <Button size="sm" variant="ghost" icon={<Table />} onClick={() => setTable(!table)}>{table ? t('stats.showCharts') : t('stats.showTable')}</Button>
      </div>

      <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
        <Tile icon={<Activity />} label={t('stats.uptime')} value={pct(s.uptime * 100)} sub={t(`stats.over.${range}` as any)} />
        <Tile icon={<Cpu />} label={t('stats.cpuAvg')} value={pct(cpu(s.cpuAvg))} sub={t('stats.peak', { value: pct(cpu(s.cpuPeak)) })} />
        <Tile icon={<MemoryStick />} label={t('stats.memAvg')} value={bytes(s.memAvg)} sub={t('stats.peakOf', { value: bytes(s.memPeak), limit: bytes(lim.mem, 0) })} />
        {hasPlayers
          ? <Tile icon={<Gamepad2 />} label={t('stats.playersPeak')} value={String(s.playersPeak)} sub={t(`stats.over.${range}` as any)} />
          : <Tile icon={<HardDrive />} label={t('common.disk')} value={bytes(pts.length ? pts[pts.length - 1].disk : 0)} sub={`/ ${bytes(lim.disk, 0)}`} />}
      </div>

      {!pts.length ? (
        <Card><Empty icon={<ChartLine />} title={t('stats.emptyTitle')}>{t('stats.noData')}</Empty></Card>
      ) : table ? (
        <Card padded={false}>
          <div className="max-h-[560px] overflow-auto">
            <table className="w-full text-[13px]">
              <thead className="sticky top-0 bg-ink-850"><tr className="border-b border-ink-700">
                <th className="th">{t('stats.time')}</th><th className="th text-right">CPU</th><th className="th text-right">{t('stats.cpuPeakCol')}</th>
                <th className="th text-right">{t('common.memory')}</th><th className="th text-right">{t('common.disk')}</th>
                {hasPlayers && <th className="th text-right">{t('stats.players')}</th>}
              </tr></thead>
              <tbody className="divide-y divide-ink-800">
                {[...pts].reverse().map((p) => (
                  <tr key={p.t}>
                    <td className="td whitespace-nowrap text-ink-300">{time(p.t)}</td>
                    <td className="td text-right tabular-nums">{pct(cpu(p.cpu))}</td>
                    <td className="td text-right tabular-nums text-ink-400">{pct(cpu(p.cpuMax))}</td>
                    <td className="td text-right tabular-nums">{bytes(p.mem)}</td>
                    <td className="td text-right tabular-nums">{bytes(p.disk)}</td>
                    {hasPlayers && <td className="td text-right tabular-nums">{p.players >= 0 ? p.players : '—'}</td>}
                  </tr>
                ))}
                {!pts.length && <tr><td className="td text-center text-ink-400" colSpan={6}>{t('stats.noData')}</td></tr>}
              </tbody>
            </table>
          </div>
        </Card>
      ) : (
        <div className="grid gap-5 lg:grid-cols-2">
          <Card title={<span className="flex items-center gap-2"><Cpu className="h-4 w-4 text-ink-400" />CPU</span>} description={lim.cpu ? t('stats.cpuOfLimit') : t('stats.cpuOfCore')}>
            <TimeChart {...common} label="CPU" fmt={pct} max={100}
              points={pts.map((p) => ({ t: p.t, v: cpu(p.cpu), extra: t('stats.peak', { value: pct(cpu(p.cpuMax)) }) }))} />
          </Card>
          <Card title={<span className="flex items-center gap-2"><MemoryStick className="h-4 w-4 text-ink-400" />{t('common.memory')}</span>} description={t('stats.memHint')}>
            <TimeChart {...common} bytes label={t('common.memory')} fmt={(v) => bytes(v, 1)} limit={lim.mem}
              points={pts.map((p) => ({ t: p.t, v: p.mem, extra: t('stats.peak', { value: bytes(p.memMax) }) }))} />
          </Card>
          <Card title={<span className="flex items-center gap-2"><HardDrive className="h-4 w-4 text-ink-400" />{t('common.disk')}</span>} description={t('stats.diskHint')}>
            <TimeChart {...common} bytes label={t('common.disk')} fmt={(v) => bytes(v, 1)} limit={lim.disk} max={Math.max(...pts.map((p) => p.disk), 0) * 1.25}
              points={pts.map((p) => ({ t: p.t, v: p.disk }))} />
          </Card>
          {hasPlayers && (
            <Card title={<span className="flex items-center gap-2"><Gamepad2 className="h-4 w-4 text-ink-400" />{t('stats.players')}</span>} description={t('stats.playersHint')}>
              <TimeChart {...common} label={t('stats.players')} fmt={(v) => String(Math.round(v))} max={4}
                points={pts.filter((p) => p.players >= 0).map((p) => ({ t: p.t, v: p.players }))} />
            </Card>
          )}
        </div>
      )}
      <p className="text-xs text-ink-500">{t('stats.footer')}</p>
    </div>
  );
}

function Tile({ icon, label, value, sub }: { icon: React.ReactNode; label: string; value: string; sub?: string }) {
  return (
    <div className="card px-5 py-4">
      <div className="flex items-center gap-1.5 text-xs font-medium text-ink-400 [&_svg]:h-3.5 [&_svg]:w-3.5">{icon}{label}</div>
      <div className="mt-1 text-xl font-semibold tabular-nums tracking-tight">{value}</div>
      {sub && <div className="mt-0.5 text-xs text-ink-400">{sub}</div>}
    </div>
  );
}
