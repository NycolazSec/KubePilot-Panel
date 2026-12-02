import { useEffect, useMemo, useRef, useState } from 'react';
import { locale, t } from '../i18n';

export type TimePoint = { t: number; v: number; extra?: string };

/**
 * One series over time: a 2 px line over a 10 % wash, hairline grid, an optional limit line, gaps where there is no
 * data (the server was off), and a crosshair that snaps to the nearest point with a tooltip (mouse, touch, or the
 * arrow keys once focused). Drawn in pixels from the container's width, so text is never stretched.
 */
export default function TimeChart({ points, from, to, bucket, max, limit, fmt, label, height = 168, bytes }: {
  points: TimePoint[]; from: number; to: number; bucket: number; max?: number; limit?: number;
  fmt: (v: number) => string; label: string; height?: number; bytes?: boolean; // bytes: round to MiB / GiB, not powers of ten
}) {
  const box = useRef<HTMLDivElement>(null);
  const [w, setW] = useState(600);
  const [hover, setHover] = useState<number | null>(null);

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(([e]) => setW(Math.max(200, Math.round(e.contentRect.width))));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  const padL = 52, padR = 12, padT = 10, padB = 24;
  const iw = w - padL - padR, ih = height - padT - padB;
  const top = useMemo(() => {
    const m = Math.max(max ?? 0, limit ?? 0, ...points.map((p) => p.v), 1e-9);
    const unit = bytes ? (m >= 2 ** 30 ? 2 ** 30 : 2 ** 20) : 1;
    return niceCeil(m / unit) * unit;
  }, [points, max, limit, bytes]);
  const x = (ts: number) => padL + ((ts - from) / Math.max(1, to - from)) * iw;
  const y = (v: number) => padT + ih - (Math.min(v, top) / top) * ih;

  // consecutive points closer than 1.5 buckets are joined; a longer gap means the server was off
  const segments = useMemo(() => {
    const out: TimePoint[][] = [];
    let cur: TimePoint[] = [];
    for (const p of points) {
      if (cur.length && p.t - cur[cur.length - 1].t > bucket * 1.5) { out.push(cur); cur = []; }
      cur.push(p);
    }
    if (cur.length) out.push(cur);
    return out;
  }, [points, bucket]);

  // ticks on round local times (every 15 min, 1 h, 6 h, 1 day…), as many as fit
  const ticks = useMemo(() => {
    const most = w < 420 ? 3 : w < 640 ? 5 : 7;
    const step = [300, 600, 900, 1800, 3600, 7200, 10800, 21600, 43200, 86400, 172800].find((st) => (to - from) / st <= most) ?? 172800;
    const off = -new Date(from * 1000).getTimezoneOffset() * 60;
    const out: number[] = [];
    for (let ts = Math.ceil((from + off) / step) * step - off; ts <= to; ts += step) out.push(ts);
    return out;
  }, [from, to, w]);
  const tickFmt = (ts: number) => new Date(ts * 1000).toLocaleString(locale, to - from > 2 * 86400 ? { weekday: 'short', day: 'numeric' } : { hour: '2-digit', minute: '2-digit' });
  const tipFmt = (ts: number) => new Date(ts * 1000).toLocaleString(locale, { weekday: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit' });

  const nearest = (px: number) => {
    if (!points.length) return null;
    const ts = from + ((px - padL) / iw) * (to - from);
    let best = 0;
    for (let i = 1; i < points.length; i++) if (Math.abs(points[i].t - ts) < Math.abs(points[best].t - ts)) best = i;
    return Math.abs(points[best].t - ts) <= Math.max(bucket, (to - from) / 40) ? best : null;
  };
  const onMove = (e: React.PointerEvent) => {
    const r = e.currentTarget.getBoundingClientRect();
    setHover(nearest(e.clientX - r.left));
  };
  const onKey = (e: React.KeyboardEvent) => {
    if (!points.length) return;
    if (e.key === 'ArrowRight') { e.preventDefault(); setHover((h) => Math.min(points.length - 1, h == null ? points.length - 1 : h + 1)); }
    if (e.key === 'ArrowLeft') { e.preventDefault(); setHover((h) => Math.max(0, h == null ? points.length - 1 : h - 1)); }
    if (e.key === 'Escape') setHover(null);
  };

  const hp = hover != null ? points[hover] : null;
  const tipLeft = hp ? Math.min(Math.max(x(hp.t) - 80, 0), w - 160) : 0;

  return (
    <div ref={box} className="relative select-none text-brand-400" tabIndex={0} role="img" aria-label={label} onKeyDown={onKey} onBlur={() => setHover(null)}
      onPointerMove={onMove} onPointerLeave={() => setHover(null)} style={{ height }}>
      <svg width={w} height={height} className="block overflow-visible">
        {[0, 0.5, 1].map((f) => (
          <g key={f}>
            <line x1={padL} x2={w - padR} y1={y(top * f)} y2={y(top * f)} className="stroke-ink-700" strokeWidth={1} shapeRendering="crispEdges" />
            <text x={padL - 8} y={y(top * f)} dy="0.32em" textAnchor="end" className="fill-ink-400 text-[11px] tabular-nums">{fmt(top * f)}</text>
          </g>
        ))}
        {ticks.map((ts, i) => (
          <text key={i} x={x(ts)} y={height - 6} textAnchor={x(ts) < padL + 24 ? 'start' : x(ts) > w - padR - 24 ? 'end' : 'middle'} className="fill-ink-400 text-[11px] tabular-nums">{tickFmt(ts)}</text>
        ))}
        {limit != null && limit > 0 && limit <= top && (
          <g>
            <line x1={padL} x2={w - padR} y1={y(limit)} y2={y(limit)} className="stroke-ink-500" strokeWidth={1} shapeRendering="crispEdges" />
            <text x={w - padR} y={y(limit) - 4} textAnchor="end" className="fill-ink-400 text-[11px]">{t('stats.limit')} {fmt(limit)}</text>
          </g>
        )}
        {segments.map((seg, i) => seg.length === 1 ? (
          <circle key={i} cx={x(seg[0].t)} cy={y(seg[0].v)} r={4} fill="currentColor" className="stroke-ink-850" strokeWidth={2} />
        ) : (
          <g key={i}>
            <path d={`M${x(seg[0].t)},${y(0)} ${seg.map((p) => `L${x(p.t)},${y(p.v)}`).join(' ')} L${x(seg[seg.length - 1].t)},${y(0)} Z`} fill="currentColor" fillOpacity={0.1} />
            <path d={seg.map((p, j) => `${j ? 'L' : 'M'}${x(p.t)},${y(p.v)}`).join(' ')} fill="none" stroke="currentColor" strokeWidth={2} strokeLinejoin="round" strokeLinecap="round" />
          </g>
        ))}
        {hp && (
          <g pointerEvents="none">
            <line x1={x(hp.t)} x2={x(hp.t)} y1={padT} y2={padT + ih} className="stroke-ink-500" strokeWidth={1} shapeRendering="crispEdges" />
            <circle cx={x(hp.t)} cy={y(hp.v)} r={4.5} fill="currentColor" className="stroke-ink-850" strokeWidth={2} />
          </g>
        )}
      </svg>
      {hp && (
        <div className="pointer-events-none absolute top-0 z-10 w-40 rounded-lg border border-ink-700 bg-ink-850 px-2.5 py-1.5 text-xs shadow-pop" style={{ left: tipLeft }}>
          <p className="text-ink-400">{tipFmt(hp.t)}</p>
          <p className="font-semibold tabular-nums text-ink-100">{fmt(hp.v)}</p>
          {hp.extra && <p className="tabular-nums text-ink-400">{hp.extra}</p>}
        </div>
      )}
    </div>
  );
}

/** 1, 2, 2.5 or 5 times a power of ten, at least v. */
function niceCeil(v: number): number {
  const p = 10 ** Math.floor(Math.log10(v));
  for (const m of [1, 2, 2.5, 5, 10]) if (m * p >= v) return m * p;
  return 10 * p;
}
