import clsx from 'clsx';
import { CircleAlert, CircleCheck, Info, LoaderCircle, X } from 'lucide-react';
import React, { createContext, useCallback, useContext, useEffect, useRef, useState } from 'react';
import { Status } from '../api';
import { statusLabel } from '../lib/format';
import { t } from '../i18n';

// ---------- Button

type BtnVariant = 'primary' | 'secondary' | 'ghost' | 'danger' | 'success';
const btnStyles: Record<BtnVariant, string> = {
  primary: 'bg-brand-600 text-white border border-brand-700 shadow-sm shadow-brand-800/25 [box-shadow:inset_0_1px_0_rgb(255_255_255/.14)] hover:bg-brand-500 hover:border-brand-600 disabled:bg-ink-750 disabled:border-ink-700 disabled:text-ink-500 disabled:shadow-none disabled:hover:bg-ink-750',
  secondary: 'bg-ink-850 text-ink-200 border border-ink-600 shadow-card hover:bg-ink-750 hover:text-ink-100',
  ghost: 'text-ink-300 border border-transparent hover:bg-ink-750 hover:text-ink-100',
  danger: 'bg-ink-850 text-red-300 border border-ink-600 shadow-card hover:border-red-500/40 hover:bg-red-500/[.07]',
  success: 'bg-ink-850 text-emerald-300 border border-ink-600 shadow-card hover:border-emerald-500/40 hover:bg-emerald-500/[.07]',
};

export function Button({ variant = 'secondary', size = 'md', loading, icon, className, children, ...rest }:
  React.ButtonHTMLAttributes<HTMLButtonElement> & { variant?: BtnVariant; size?: 'sm' | 'md'; loading?: boolean; icon?: React.ReactNode }) {
  return (
    <button
      {...rest}
      disabled={rest.disabled || loading}
      className={clsx(
        'inline-flex items-center justify-center gap-1.5 rounded-md font-medium transition-[background-color,border-color,color,box-shadow] active:translate-y-px disabled:opacity-60 disabled:cursor-not-allowed disabled:active:translate-y-0 whitespace-nowrap select-none [&_svg]:h-3.5 [&_svg]:w-3.5',
        size === 'sm' ? 'h-8 px-2.5 text-xs' : 'h-9 px-3.5 text-[13px]',
        btnStyles[variant], className,
      )}
    >
      {loading ? <LoaderCircle className="animate-spin" /> : icon}
      {children}
    </button>
  );
}

export function IconButton({ title, className, children, ...rest }: React.ButtonHTMLAttributes<HTMLButtonElement> & { title: string }) {
  return (
    <button {...rest} title={title} aria-label={title}
      className={clsx('inline-flex h-8 w-8 items-center justify-center rounded-md text-ink-400 transition-colors hover:bg-ink-750 hover:text-ink-100 disabled:opacity-40 [&_svg]:h-4 [&_svg]:w-4', className)}>
      {children}
    </button>
  );
}

// ---------- Layout bits

export function Card({ className, children, title, actions, padded = true, description }: { className?: string; children: React.ReactNode; title?: React.ReactNode; actions?: React.ReactNode; padded?: boolean; description?: React.ReactNode }) {
  return (
    <section className={clsx('card', className)}>
      {(title || actions) && (
        <header className="flex min-h-[60px] flex-wrap items-center justify-between gap-3 border-b border-ink-700 px-5 py-3.5">
          <div className="min-w-0">
            <h3 className="text-[15px] font-semibold text-ink-100">{title}</h3>
            {description && <p className="mt-0.5 text-[13px] leading-relaxed text-ink-400">{description}</p>}
          </div>
          <div className="flex shrink-0 flex-wrap items-center gap-2">{actions}</div>
        </header>
      )}
      <div className={clsx(padded && 'p-5')}>{children}</div>
    </section>
  );
}

export function PageHeader({ title, subtitle, actions, icon }: { title: React.ReactNode; subtitle?: React.ReactNode; actions?: React.ReactNode; icon?: React.ReactNode }) {
  return (
    <div className="mb-6 flex flex-wrap items-center justify-between gap-4">
      <div className="flex min-w-0 items-center gap-3.5">
        {icon && <div className="flex h-10 w-10 shrink-0 items-center justify-center rounded-lg border border-brand-500/20 bg-brand-500/10 text-brand-400 [&_svg]:h-5 [&_svg]:w-5">{icon}</div>}
        <div className="min-w-0">
          <h1 className="text-[22px] font-semibold leading-tight tracking-tight text-ink-100">{title}</h1>
          {subtitle && <p className="mt-1 max-w-2xl text-[13px] leading-relaxed text-ink-400">{subtitle}</p>}
        </div>
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}

export function Field({ label, hint, children, className }: { label: string; hint?: React.ReactNode; children: React.ReactNode; className?: string }) {
  return (
    <label className={clsx('block', className)}>
      <span className="label">{label}</span>
      {children}
      {hint && <span className="mt-1.5 block text-xs text-ink-400">{hint}</span>}
    </label>
  );
}

export function Toggle({ checked, onChange, label }: { checked: boolean; onChange: (v: boolean) => void; label?: string }) {
  return (
    <button type="button" role="switch" aria-checked={checked} onClick={() => onChange(!checked)} className="inline-flex items-center gap-2.5 text-[13px] text-ink-200">
      <span className={clsx('relative h-5 w-9 shrink-0 rounded-full border transition-colors', checked ? 'border-brand-600 bg-brand-600' : 'border-ink-600 bg-ink-700')}>
        <span className={clsx('absolute top-[2px] h-3.5 w-3.5 rounded-full bg-white shadow-sm transition-all', checked ? 'left-[18px]' : 'left-[2px]')} />
      </span>
      {label}
    </button>
  );
}

export function Spinner({ className }: { className?: string }) {
  return <LoaderCircle className={clsx('h-4 w-4 animate-spin text-ink-400', className)} />;
}

export function Loading({ label = t('common.loading') }: { label?: string }) {
  return <div className="flex items-center justify-center gap-2.5 py-14 text-[13px] text-ink-400"><Spinner /> {label}</div>;
}

export function Empty({ icon, title, children }: { icon?: React.ReactNode; title: string; children?: React.ReactNode }) {
  return (
    <div className="flex flex-col items-center justify-center px-6 py-12 text-center">
      {icon && <div className="mb-4 flex h-12 w-12 items-center justify-center rounded-full border border-brand-500/20 bg-brand-500/10 text-brand-400 [&_svg]:h-5 [&_svg]:w-5">{icon}</div>}
      <p className="text-sm font-medium text-ink-100">{title}</p>
      {children && <div className="mt-1 max-w-md text-[13px] text-ink-400">{children}</div>}
    </div>
  );
}

export function ErrorBox({ error }: { error: string }) {
  return <div className="flex items-start gap-2 rounded-md border border-red-500/30 bg-red-500/[.07] px-3 py-2.5 text-[13px] text-red-200"><CircleAlert className="mt-0.5 h-4 w-4 shrink-0 text-red-400" />{error}</div>;
}

type BadgeColor = 'gray' | 'green' | 'red' | 'yellow' | 'violet' | 'blue';
const badgeStyles: Record<BadgeColor, string> = {
  gray: 'bg-ink-750 text-ink-300 ring-ink-600',
  green: 'bg-emerald-500/10 text-emerald-300 ring-emerald-500/25',
  red: 'bg-red-500/10 text-red-300 ring-red-500/25',
  yellow: 'bg-amber-500/10 text-amber-300 ring-amber-500/25',
  violet: 'bg-brand-500/10 text-brand-300 ring-brand-500/25',
  blue: 'bg-sky2-500/10 text-sky2-400 ring-sky2-500/25',
};

export function Badge({ color = 'gray', children }: { color?: BadgeColor; children: React.ReactNode }) {
  return <span className={clsx('inline-flex h-[22px] items-center gap-1.5 whitespace-nowrap rounded-full px-2.5 text-2xs font-medium ring-1 ring-inset [&_svg]:h-3 [&_svg]:w-3', badgeStyles[color])}>{children}</span>;
}

export const statusColor: Record<Status, string> = {
  running: 'bg-emerald-400', starting: 'bg-amber-400', stopping: 'bg-amber-400', installing: 'bg-sky2-400', offline: 'bg-ink-500', crashed: 'bg-red-500',
  sleeping: 'bg-brand-400',
};

export function StatusDot({ status, className }: { status: Status; className?: string }) {
  const transitional = status === 'starting' || status === 'stopping' || status === 'installing';
  return <span className={clsx('inline-block h-2 w-2 shrink-0 rounded-full', statusColor[status], transitional && 'animate-pulse', className)} />;
}

const statusBadge: Record<Status, BadgeColor> = { running: 'green', starting: 'yellow', stopping: 'yellow', installing: 'blue', offline: 'gray', crashed: 'red', sleeping: 'violet' };

export function StatusPill({ status }: { status: Status }) {
  return <Badge color={statusBadge[status]}><StatusDot status={status} className="!h-1.5 !w-1.5" />{statusLabel[status]}</Badge>;
}

export function Bar({ value, max, className }: { value: number; max: number; className?: string }) {
  const pct = max > 0 ? Math.min(100, (value / max) * 100) : 0;
  return (
    <div className={clsx('h-1.5 overflow-hidden rounded-full bg-ink-700/70', className)}>
      <div className={clsx('h-full rounded-full transition-[width] duration-700', pct > 90 ? 'bg-red-500' : pct > 75 ? 'bg-amber-400' : 'bg-brand-500')} style={{ width: `${pct}%` }} />
    </div>
  );
}

export function Tabs<T extends string>({ value, onChange, items }: { value: T; onChange: (v: T) => void; items: { id: T; label: React.ReactNode }[] }) {
  return (
    <div className="inline-flex h-9 items-center rounded-md border border-ink-700 bg-ink-750/70 p-0.5">
      {items.map((it) => (
        <button key={it.id} onClick={() => onChange(it.id)}
          className={clsx('h-full rounded-[5px] px-3 text-xs font-medium transition-colors', value === it.id ? 'bg-ink-850 text-ink-100 shadow-card ring-1 ring-ink-700' : 'text-ink-400 hover:text-ink-200')}>
          {it.label}
        </button>
      ))}
    </div>
  );
}

// ---------- Modal

export function Modal({ open, onClose, title, children, footer, wide }: { open: boolean; onClose: () => void; title: React.ReactNode; children: React.ReactNode; footer?: React.ReactNode; wide?: boolean | 'xl' }) {
  useEffect(() => {
    if (!open) return;
    const h = (e: KeyboardEvent) => e.key === 'Escape' && onClose();
    window.addEventListener('keydown', h);
    return () => window.removeEventListener('keydown', h);
  }, [open, onClose]);
  if (!open) return null;
  return (
    // The dialog never grows taller than the screen: only its body scrolls, so the title and the
    // footer buttons stay visible, and the top can never end up out of reach (long forms).
    <div className="fixed inset-0 z-50 flex animate-fade-in items-center justify-center bg-[rgb(7_8_13/.55)] p-2 backdrop-blur-[2px] sm:p-4" onMouseDown={(e) => e.target === e.currentTarget && onClose()}>
      <div role="dialog" aria-modal="true" className={clsx('flex max-h-full w-full animate-pop-in flex-col rounded-lg border border-ink-700 bg-ink-850 shadow-pop', wide === 'xl' ? 'max-w-5xl' : wide ? 'max-w-3xl' : 'max-w-lg')}>
        <div className="flex shrink-0 items-center justify-between gap-3 border-b border-ink-700 px-5 py-4">
          <h3 className="min-w-0 truncate text-base font-semibold">{title}</h3>
          <IconButton title={t('common.close')} onClick={onClose}><X /></IconButton>
        </div>
        <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain p-5">{children}</div>
        {footer && <div className="flex shrink-0 flex-wrap items-center justify-end gap-2 rounded-b-lg border-t border-ink-700 bg-ink-900/70 px-5 py-3">{footer}</div>}
      </div>
    </div>
  );
}

// ---------- Toasts + confirm

type Toast = { id: number; kind: 'ok' | 'err' | 'info'; text: string };
type ConfirmOpts = { title: string; body?: React.ReactNode; confirm?: string; danger?: boolean };
type Ctx = {
  toast: (text: string, kind?: Toast['kind']) => void;
  confirm: (o: ConfirmOpts) => Promise<boolean>;
  prompt: (title: string, initial?: string, label?: string) => Promise<string | null>;
};
const UICtx = createContext<Ctx>(null!);
export const useUI = () => useContext(UICtx);

export function UIProvider({ children }: { children: React.ReactNode }) {
  const [toasts, setToasts] = useState<Toast[]>([]);
  const [conf, setConf] = useState<(ConfirmOpts & { resolve: (v: boolean) => void }) | null>(null);
  const [prm, setPrm] = useState<{ title: string; label?: string; value: string; resolve: (v: string | null) => void } | null>(null);
  const seq = useRef(0);

  const toast = useCallback((text: string, kind: Toast['kind'] = 'ok') => {
    const id = ++seq.current;
    setToasts((t) => [...t, { id, kind, text }]);
    setTimeout(() => setToasts((t) => t.filter((x) => x.id !== id)), kind === 'err' ? 6000 : 3500);
  }, []);
  const confirm = useCallback((o: ConfirmOpts) => new Promise<boolean>((resolve) => setConf({ ...o, resolve })), []);
  const prompt = useCallback((title: string, initial = '', label?: string) => new Promise<string | null>((resolve) => setPrm({ title, label, value: initial, resolve })), []);

  const closeConf = (v: boolean) => { conf?.resolve(v); setConf(null); };
  const closePrm = (v: string | null) => { prm?.resolve(v); setPrm(null); };

  return (
    <UICtx.Provider value={{ toast, confirm, prompt }}>
      {children}
      <div className="pointer-events-none fixed bottom-4 right-4 z-[60] flex w-[min(360px,calc(100vw-2rem))] flex-col gap-2">
        {toasts.map((t) => (
          <div key={t.id} className={clsx('pointer-events-auto flex animate-pop-in items-start gap-2.5 rounded-lg border border-l-[3px] border-ink-700 bg-ink-850 px-3.5 py-3 text-[13px] shadow-pop', t.kind === 'err' ? 'border-l-red-500' : t.kind === 'info' ? 'border-l-sky2-500' : 'border-l-emerald-500')}>
            {t.kind === 'err' ? <CircleAlert className="mt-0.5 h-4 w-4 shrink-0 text-red-400" /> : t.kind === 'info' ? <Info className="mt-0.5 h-4 w-4 shrink-0 text-sky2-400" /> : <CircleCheck className="mt-0.5 h-4 w-4 shrink-0 text-emerald-400" />}
            <span className="text-ink-100">{t.text}</span>
          </div>
        ))}
      </div>
      <Modal open={!!conf} onClose={() => closeConf(false)} title={conf?.title}
        footer={<>
          <Button variant="ghost" onClick={() => closeConf(false)}>{t('common.cancel')}</Button>
          <Button variant={conf?.danger ? 'danger' : 'primary'} onClick={() => closeConf(true)} autoFocus>{conf?.confirm || t('common.confirm')}</Button>
        </>}>
        <div className="text-[13px] leading-relaxed text-ink-300">{conf?.body}</div>
      </Modal>
      <Modal open={!!prm} onClose={() => closePrm(null)} title={prm?.title}
        footer={<>
          <Button variant="ghost" onClick={() => closePrm(null)}>{t('common.cancel')}</Button>
          <Button variant="primary" onClick={() => closePrm(prm?.value ?? '')}>{t('common.ok')}</Button>
        </>}>
        <form onSubmit={(e) => { e.preventDefault(); closePrm(prm?.value ?? ''); }}>
          {prm?.label && <span className="label">{prm.label}</span>}
          <input autoFocus className="input" value={prm?.value ?? ''} onChange={(e) => prm && setPrm({ ...prm, value: e.target.value })} />
        </form>
      </Modal>
    </UICtx.Provider>
  );
}

// ---------- Data hook

export function useLoad<T>(fn: () => Promise<T>, deps: unknown[] = []) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState('');
  const [loading, setLoading] = useState(true);
  const fnRef = useRef(fn);
  fnRef.current = fn;
  const reload = useCallback(async (silent = false) => {
    if (!silent) setLoading(true);
    try {
      setData(await fnRef.current());
      setError('');
    } catch (e: any) {
      setError(e.message || String(e));
    } finally {
      setLoading(false);
    }
  }, []);
  // eslint-disable-next-line react-hooks/exhaustive-deps
  useEffect(() => { reload(); }, deps);
  return { data, error, loading, reload, setData };
}
