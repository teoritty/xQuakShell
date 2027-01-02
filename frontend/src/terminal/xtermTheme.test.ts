import assert from 'node:assert';
import { amoledTerminalTheme, defaultTerminalTheme, repaintTerminalTheme, terminalThemeFor } from './xtermTheme';

// The two palettes differ in exactly the colours that make the field black - anything
// else moving would change how the same script output reads in one theme but not the
// other. xterm takes literal hex values, so the CSS data-theme cascade cannot reach it
// and this table is the only place the terminal's background is decided.
assert.strictEqual(terminalThemeFor('amoled').background, '#000000', 'AMOLED terminal background must be true black');
assert.strictEqual(
  terminalThemeFor('amoled').black,
  '#000000',
  'ANSI black follows the field - otherwise apps that paint with ANSI black punch grey rectangles into a true-black terminal',
);
assert.strictEqual(terminalThemeFor('amoled').red, defaultTerminalTheme.red, 'the shared ANSI 16 must not drift per theme');
assert.notStrictEqual(terminalThemeFor('amoled'), defaultTerminalTheme, 'the AMOLED table is its own object');
assert.strictEqual(terminalThemeFor('dark'), defaultTerminalTheme, 'the dark theme reuses the shipped table unchanged');
assert.strictEqual(terminalThemeFor(undefined), defaultTerminalTheme, 'no stored theme paints the default terminal');
assert.strictEqual(terminalThemeFor('made-up'), defaultTerminalTheme, 'an unknown theme name must not pick the AMOLED field');
assert.strictEqual(defaultTerminalTheme.background, '#1e1e1e', 'the dark terminal background must not move with the AMOLED addition');
assert.strictEqual(amoledTerminalTheme.foreground, defaultTerminalTheme.foreground, 'foreground stays the default; the user font colour overrides it at mount');

// repaintTerminalTheme touches only the xterm shape it assigns through (xterm redraws
// on an options.theme write), so the fakes below carry nothing else. The user's font
// colour lives in the foreground slot of the theme object and must survive the swap.
{
  const term: Parameters<typeof repaintTerminalTheme>[0] = { options: { theme: { foreground: '#ff0055' } } };
  repaintTerminalTheme(term, 'amoled');
  assert.strictEqual(term.options.theme?.background, '#000000', 'a live repaint applies the AMOLED field');
  assert.strictEqual(term.options.theme?.foreground, '#ff0055', "the user's own font colour survives the repaint");

  const bare: Parameters<typeof repaintTerminalTheme>[0] = { options: {} };
  repaintTerminalTheme(bare, 'dark');
  assert.strictEqual(bare.options.theme?.background, '#1e1e1e', 'a repaint without a prior theme paints the default field');
}

console.log('xtermTheme.test.ts: all assertions passed');
