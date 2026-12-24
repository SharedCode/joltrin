const v = (name, dark) => `rgb(var(--c-${name}, ${dark}) / <alpha-value>)`;

module.exports = {
  content: ['./index.html', '../pilot/index.html', '../secure-agents/index.html'],
  darkMode: 'class',
  theme: {
    extend: {
      textColor: { white: v('fg', '255 255 255') },
      colors: {
        // A page can set these --c- values to follow the system light setting. Without them it is dark.
        // slate-500 is 4.0:1 on the dark panels, under the 4.5:1 small text needs, so it is lifted.
        slate: { 200: v('slate-200', '226 232 240'), 300: v('slate-300', '203 213 225'), 400: v('slate-400', '148 163 184'), 500: v('slate-500', '128 143 165') },
        brand: { 50:'#ecfdf5', 100:'#d1fae5', 400:'#34d399', 500:'#10b981', 600:'#059669', 700:'#047857' },
        dark: { 950: v('dark-950', '7 9 14'), 900: v('dark-900', '11 15 23'), 850: v('dark-850', '17 23 38'), 800: v('dark-800', '24 34 56'), 700: v('dark-700', '34 48 78'), 600: v('dark-600', '51 65 85') },
        accent: { cyan:'#06B6D4', violet:'#8B5CF6', amber:'#F59E0B', rose:'#f43f5e' }
      },
      fontFamily: {
        sans: ['Inter', 'system-ui', '-apple-system', 'sans-serif'],
        mono: ['JetBrains Mono', 'Fira Code', 'monospace']
      }
    }
  }
};
