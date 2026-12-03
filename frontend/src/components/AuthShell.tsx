import LanguageSelect from './LanguageSelect';
import { ThemeSwitch } from './Layout';
import { t } from '../i18n';

/** Frame of the signed-out pages: logo, title, card, language. */
export default function AuthShell({ title, subtitle, children }: { title: string; subtitle?: string; children: React.ReactNode }) {
  return (
    <div className="relative flex min-h-full flex-col items-center justify-center overflow-hidden bg-ink-900 px-4 py-12">
      {/* a soft glow and a faint grid behind the card */}
      <div aria-hidden className="pointer-events-none absolute inset-0 bg-[radial-gradient(ellipse_60%_45%_at_50%_0%,rgb(122_107_241/.16),transparent_70%)]" />
      <div aria-hidden className="pointer-events-none absolute inset-0 opacity-[.35] [background-image:linear-gradient(rgb(var(--ink-700))_1px,transparent_1px),linear-gradient(90deg,rgb(var(--ink-700))_1px,transparent_1px)] [background-size:44px_44px] [mask-image:radial-gradient(ellipse_70%_55%_at_50%_30%,black,transparent)]" />
      <div className="relative w-full max-w-[380px] animate-pop-in">
        <div className="mb-7 flex flex-col items-center text-center">
          <div className="flex h-14 w-14 items-center justify-center rounded-2xl border border-ink-700 bg-ink-850 shadow-card"><img src="/kubepilot.svg" alt="" width={34} height={34} /></div>
          <h1 className="mt-5 text-2xl font-semibold tracking-tight">{title}</h1>
          {subtitle && <p className="mt-1.5 text-sm text-ink-400">{subtitle}</p>}
        </div>
        {children}
        <p className="mt-7 text-center text-2xs text-ink-500">{t('login.footer')}</p>
        <div className="mt-4 flex items-center justify-center gap-3"><LanguageSelect compact /><ThemeSwitch /></div>
      </div>
    </div>
  );
}
