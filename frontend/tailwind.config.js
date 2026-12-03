import colors from 'tailwindcss/colors';

// Every neutral (ink) and the text shades of the accent and status colors are CSS variables (src/index.css), so one
// class works in both themes: light by default, dark with prefers-color-scheme or the user's choice, and any subtree
// can be forced dark with the `dark` class (console, code editor).
const v = (name) => `rgb(var(--${name}) / <alpha-value>)`;
const themed = (family, base) => ({ ...base, 200: v(`${family}-200`), 300: v(`${family}-300`), 400: v(`${family}-400`) });

/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      fontFamily: {
        sans: ['"Inter Variable"', 'system-ui', 'sans-serif'],
        mono: ['"JetBrains Mono"', 'ui-monospace', 'monospace'],
      },
      colors: {
        // neutrals: 950/900 backgrounds, 850 cards, 800 raised, 750 hover, 700/600 borders, 500-100 text
        ink: Object.fromEntries([950, 900, 850, 800, 750, 700, 600, 500, 400, 300, 200, 100].map((n) => [n, v(`ink-${n}`)])),
        // the one accent, from the logo (#6d5df6 between its violet and its blue)
        brand: themed('brand', {
          50: '#f3f1ff', 100: '#e8e4ff', 500: '#6d5df6', 600: '#5b4bea', 700: '#4a3bd0', 800: '#3b2fa6',
        }),
        sky2: { 400: v('sky2-400'), 500: '#3b82f6' },
        red: themed('red', colors.red),
        emerald: themed('emerald', colors.emerald),
        amber: themed('amber', colors.amber),
        green: themed('green', colors.green),
      },
      fontSize: { '2xs': ['11px', '16px'] },
      boxShadow: {
        card: 'var(--shadow-card)',
        pop: 'var(--shadow-pop)',
      },
      keyframes: {
        'fade-in': { from: { opacity: 0 }, to: { opacity: 1 } },
        'pop-in': { from: { opacity: 0, transform: 'translateY(4px) scale(.985)' }, to: { opacity: 1, transform: 'none' } },
      },
      animation: { 'fade-in': 'fade-in .12s ease-out', 'pop-in': 'pop-in .14s ease-out' },
    },
  },
  plugins: [],
};
