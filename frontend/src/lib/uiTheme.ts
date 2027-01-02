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

/**
 * Selects the palette by tagging the document root, then announces the switch so the
 * terminal (which cannot see CSS variables) repaints. Dispatching here rather than at
 * each call site is what keeps startup, vault unlock, sync and the settings dialog's
 * live preview on one code path.
 */
export function applyUiTheme(value: unknown): void {
  const theme = normalizeUiTheme(value);
  document.documentElement.dataset.theme = theme;
  window.dispatchEvent(new CustomEvent('ui-theme-changed', { detail: { theme } }));
}
