// The UI palettes. Every colour lives in style.css: the default palette is the `:root`
// block, and each other theme is a token-override block keyed by the `data-theme`
// attribute this file sets. Nothing here carries a colour because the stylesheet, not
// JavaScript, is what every component and the CodeMirror theme already read; the one
// renderer that wants literal hex values (xterm) listens for the event below.
export const UI_THEMES = ['dark', 'amoled'] as const;
export type UiTheme = (typeof UI_THEMES)[number];

/**
 * Maps a stored theme name to a palette. A theme string can arrive from a vault synced
 * by another device running a newer build, and an unknown name must degrade to the
 * shipped default palette rather than to an unstyled document.
 */
export function normalizeUiTheme(value: unknown): UiTheme {
  return value === 'amoled' ? 'amoled' : 'dark';
}

const STORAGE_KEY = 'xqs.theme';

/**
 * The palette name is mirrored outside the vault so the first frame can be drawn in
 * the user's theme. Settings live inside vault.age, so the real value is unreadable
 * until the master password has been typed - and the screen asking for it is the one
 * a user who chose AMOLED for night work most wants painted in it. The vault stays the
 * source of truth: applyAppearanceSettings corrects the mirror the moment settings
 * load. A theme name is a UI preference, not a secret, which is what makes localStorage
 * the right place for it - the same shape as the locale mirror in i18n/persist.ts.
 */
export function readStoredUiTheme(): string | null {
  try {
    const stored = window.localStorage.getItem(STORAGE_KEY);
    return stored && stored.trim() ? stored : null;
  } catch {
    // Storage can be unavailable (disabled, or a quota-exhausted profile). The shipped
    // default palette is the answer then, and it is not worth failing startup over a preference.
    return null;
  }
}

/**
 * Selects the palette by tagging the document root, keeps the localStorage mirror in
 * step, and announces the switch so the terminal (which cannot see CSS variables)
 * repaints. Dispatching here rather than at each call site is what keeps startup,
 * vault unlock, sync and the settings dialog's live preview on one code path - and
 * it is why the mirror can never lag a theme the user actually sees.
 */
export function applyUiTheme(value: unknown): void {
  const theme = normalizeUiTheme(value);
  document.documentElement.dataset.theme = theme;
  try {
    window.localStorage.setItem(STORAGE_KEY, theme);
  } catch {
    // Mirroring is best-effort; painting the palette is the contract. Startup reads
    // the mirror again next time and reconcile corrects it after unlock.
  }
  window.dispatchEvent(new CustomEvent('ui-theme-changed', { detail: { theme } }));
}
