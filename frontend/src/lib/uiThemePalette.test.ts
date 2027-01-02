// Source-scanning guard for the accent contract, in the spirit of sharedControlWidth.test.ts.
//
// A theme block in style.css overrides palette tokens; anything it does not override silently
// keeps the default palette's value. The AMOLED theme shipped with a blue accent for exactly
// that reason - nothing forced a new theme to state the accent family, and `button.primary`
// and two components carried a hardcoded `color: #fff`, so a light accent would have painted
// white on white. Both halves are now rules:
//
//   1. every :root[data-theme=…] block overrides the whole accent family
//      (--accent, --accent-hover, --accent-muted, --accent-contrast);
//   2. any rule that fills a surface with the accent takes its text color from a var() -
//      the --accent-contrast token - never a literal.
//
// Scanning source rather than a browser is deliberate: these failures are invisible per theme
// until a human opens the right dialog, which is how the blue survived the first round.
import { readFileSync, readdirSync } from 'node:fs';
import { dirname, join, relative } from 'node:path';
import { fileURLToPath } from 'node:url';

function assert(cond: boolean, msg: string): void {
  if (!cond) throw new Error(msg);
}

const HERE = dirname(fileURLToPath(import.meta.url));
const SRC = join(HERE, '..');
const GLOBAL_CSS = join(SRC, 'style.css');

function stripComments(css: string): string {
  return css.replace(/\/\*[\s\S]*?\*\//g, '');
}

function walk(dir: string, ext: string): string[] {
  const out: string[] = [];
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    if (entry.name === 'node_modules') continue;
    const full = join(dir, entry.name);
    if (entry.isDirectory()) out.push(...walk(full, ext));
    else if (entry.name.endsWith(ext)) out.push(full);
  }
  return out;
}

const ACCENT_FAMILY = ['--accent', '--accent-hover', '--accent-muted', '--accent-contrast'];

// --- 1. every theme block states the whole accent family ---
const globalCss = stripComments(readFileSync(GLOBAL_CSS, 'utf8'));
const rootRe = /:root(\[data-theme='([^']+)'\])?\s*\{([^{}]*)\}/g;
const themeBlocks: { name: string; body: string }[] = [];
let m: RegExpExecArray | null;
while ((m = rootRe.exec(globalCss)) !== null) {
  themeBlocks.push({ name: m[2] ?? ':root', body: m[3] });
}
assert(themeBlocks.length >= 2, 'expected :root plus at least one [data-theme] block in style.css — the scan would pass vacuously');

const rootBlock = themeBlocks.find((b) => b.name === ':root');
assert(rootBlock !== undefined, 'style.css has no bare :root palette block');
for (const token of ACCENT_FAMILY) {
  assert(
    rootBlock!.body.includes(`${token}:`),
    `the default :root palette does not declare ${token}, so themes cannot override it`,
  );
}
for (const block of themeBlocks) {
  if (block.name === ':root') continue;
  const missing = ACCENT_FAMILY.filter((t) => !block.body.includes(`${t}:`));
  assert(
    missing.length === 0,
    `theme '${block.name}' inherits ${missing.join(', ')} from the default palette — a theme must state the ` +
      'whole accent family, or its buttons and checkmarks silently keep another theme’s colours',
  );
}

// The palette is dark in every theme, and native widgets (checkbox fields, the check glyph)
// follow color-scheme, not the tokens. Losing this declaration brings white UA boxes back.
assert(
  /(^|[;\s])color-scheme\s*:\s*dark\s*;/.test(rootBlock!.body),
  'style.css no longer declares color-scheme: dark on :root, so Blink paints native controls light',
);

// --- 2. accent-filled rules never paint literal text colors ---
type Rule = { selector: string; body: string };

function rules(css: string): Rule[] {
  const out: Rule[] = [];
  const re = /([^{}]+)\{([^{}]*)\}/g;
  let r: RegExpExecArray | null;
  while ((r = re.exec(css)) !== null) {
    if (r[1].includes('@')) continue;
    out.push({ selector: r[1].trim(), body: r[2] });
  }
  return out;
}

// Solid accent fills only: --accent-muted is a wash, text colored literally on a wash is
// readable by construction and not this contract's problem.
const ACCENT_FILL_RE = /background(-color)?\s*:\s*var\(--accent(-hover)?\)/;
// color declarations, excluding background-color/border-color and friends.
const COLOR_RE = /(^|[;\s])color\s*:\s*([^;]+)/g;

const offenders: string[] = [];
const styleSources = [...walk(SRC, '.css'), ...walk(SRC, '.svelte')];
for (const file of styleSources) {
  const raw = readFileSync(file, 'utf8');
  // A component's CSS lives in its <style> block; style.css has none, so the fallback covers it.
  const blocks = [...raw.matchAll(/<style[^>]*>([\s\S]*?)<\/style>/g)].map((b) => b[1]);
  const chunks = blocks.length > 0 ? blocks : [raw];
  for (const chunk of chunks) {
    for (const rule of rules(stripComments(chunk))) {
      if (!ACCENT_FILL_RE.test(rule.body)) continue;
      let c: RegExpExecArray | null;
      COLOR_RE.lastIndex = 0;
      while ((c = COLOR_RE.exec(rule.body)) !== null) {
        const value = c[2].trim();
        if (!value.startsWith('var(')) {
          offenders.push(`${relative(SRC, file)}: ${rule.selector} → color: ${value}`);
        }
      }
    }
  }
}
assert(
  offenders.length === 0,
  'a rule fills with the accent and paints text with a literal color — take it from ' +
    'var(--accent-contrast) so every theme can flip it:\n  ' + offenders.join('\n  '),
);

console.log('uiThemePalette: ok');
