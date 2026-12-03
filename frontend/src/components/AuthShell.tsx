import { Check } from 'lucide-react';
import LanguageSelect from './LanguageSelect';
import { ThemeSwitch } from './Layout';
import { t } from '../i18n';

/** Frame of the signed-out pages: the brand panel (large screens), then the title, the form and the language. */
export default function AuthShell({ title, subtitle, children }: { title: string; subtitle?: string; children: React.ReactNode }) {
  return (
    <div className="flex min-h-full bg-ink-900">
      {/* the logo's navy tile, its hexagon as a faint pattern and its gradient as light */}
      <aside className="sidebar relative hidden w-[44%] max-w-[620px] shrink-0 flex-col justify-between overflow-hidden border-r p-12 lg:flex">
        <div aria-hidden className="pointer-events-none absolute inset-0 bg-[radial-gradient(ellipse_70%_50%_at_20%_0%,rgb(139_92_246/.28),transparent_70%),radial-gradient(ellipse_60%_45%_at_100%_100%,rgb(59_130_246/.2),transparent_70%)]" />
        <div aria-hidden className="pointer-events-none absolute inset-0 opacity-[.07] [background-image:url(&quot;data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' width='56' height='64' viewBox='0 0 56 64'%3E%3Cpath d='M28 2 L54 17 V47 L28 62 L2 47 V17 Z' fill='none' stroke='white' stroke-width='1.2'/%3E%3C/svg%3E&quot;)] [background-size:56px_64px]" />
        <div className="relative flex items-center gap-3">
          <img src="/kubepilot.svg" alt="" width={40} height={40} />
          <span className="text-lg font-semibold tracking-tight text-white">KubePilot</span>
        </div>
        <div className="relative">
          <h2 className="max-w-md text-[32px] font-semibold leading-[1.15] tracking-tight text-white">{t('auth.tagline')}</h2>
          <ul className="mt-8 space-y-3.5">
            {[t('auth.point1'), t('auth.point2'), t('auth.point3')].map((p) => (
              <li key={p} className="flex items-start gap-3 text-[15px] text-white/70">
                <span className="brand-gradient mt-0.5 flex h-5 w-5 shrink-0 items-center justify-center rounded-full"><Check className="h-3 w-3 text-white" strokeWidth={3} /></span>{p}
              </li>
            ))}
          </ul>
        </div>
        <p className="relative text-xs text-white/35">{t('login.footer')}</p>
      </aside>

      <main className="flex flex-1 flex-col items-center justify-center px-4 py-12 sm:px-8">
        <div className="w-full max-w-[400px] animate-pop-in">
          <div className="mb-8">
            <img src="/kubepilot.svg" alt="" width={44} height={44} className="mb-6 lg:hidden" />
            <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
            {subtitle && <p className="mt-1.5 text-sm text-ink-400">{subtitle}</p>}
          </div>
          {children}
          <p className="mt-6 text-center text-2xs text-ink-500 lg:hidden">{t('login.footer')}</p>
          <div className="mt-8 flex items-center justify-between gap-3 border-t border-ink-700 pt-5"><LanguageSelect compact /><ThemeSwitch /></div>
        </div>
      </main>
    </div>
  );
}
