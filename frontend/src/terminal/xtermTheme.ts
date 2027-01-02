// The terminal's colours.
//
// A table of values with no behaviour, lifted out of the renderer so the file that draws a terminal
// is about drawing one. Settings may override any of these at runtime; this is what a terminal
// looks like before anyone has said otherwise.

import type { ITheme } from '@xterm/xterm';
import { normalizeUiTheme } from '../lib/uiTheme';

export const defaultTerminalTheme = {
  background: '#1e1e1e',
  foreground: '#cccccc',
  cursor: '#ffffff',
  selectionBackground: 'rgba(255, 255, 255, 0.30)',
  selectionForeground: '#000000',
  selectionInactiveBackground: 'rgba(255, 255, 255, 0.15)',
  black: '#1e1e1e',
  red: '#f44747',
  green: '#6a9955',
  yellow: '#d7ba7d',
  blue: '#569cd6',
  magenta: '#c586c0',
  cyan: '#4ec9b0',
  white: '#d4d4d4',
  brightBlack: '#808080',
  brightRed: '#f44747',
  brightGreen: '#6a9955',
  brightYellow: '#d7ba7d',
  brightBlue: '#569cd6',
  brightMagenta: '#c586c0',
  brightCyan: '#4ec9b0',
  brightWhite: '#e0e0e0',
};

// The AMOLED peer of the default palette. xterm takes literal hex values, so the
// data-theme cascade in style.css cannot reach it; this table is what keeps the
// terminal in step with that theme. Only the background and ANSI black move, so an
// application painting ANSI black does not punch grey rectangles into the true-black
// field. The rest of the ANSI 16 stays identical to the default, so the same script
// output reads exactly the same in both UI themes.
export const amoledTerminalTheme = {
  ...defaultTerminalTheme,
  background: '#000000',
  black: '#000000',
};

/** Chooses the terminal palette matching a UI theme name; unknown names get the default. */
export function terminalThemeFor(theme: unknown): typeof defaultTerminalTheme {
  return normalizeUiTheme(theme) === 'amoled' ? amoledTerminalTheme : defaultTerminalTheme;
}

/**
 * Repaints a live terminal when the UI theme switches. xterm redraws when its
 * `options.theme` is assigned, and the user's own font colour rides in the foreground
 * slot of that theme object - it is a per-user setting, not palette state, so it is
 * carried across the swap rather than reset to the palette default.
 */
export function repaintTerminalTheme(term: { options: { theme?: ITheme } }, theme: unknown): void {
  const foreground = term.options.theme?.foreground;
  term.options.theme = {
    ...terminalThemeFor(theme),
    ...(foreground ? { foreground } : {}),
  };
}
