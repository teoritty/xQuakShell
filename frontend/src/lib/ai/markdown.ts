// The markdown parser behind the AI panel, kept deliberately small and deliberately structural.
//
// A model answer is untrusted text rendered next to live Wails bindings, so this parser's contract
// is the panel's `{@html}` ban restated as data: it recognises formatting and nothing else. HTML
// stays literal text, an image stays literal text, and a link survives only when it is http(s) -
// the same scheme gate `openExternal` enforces at the operating-system door. What comes out is a
// block/inline tree the Svelte renderer walks with plain interpolation, so escaping is not a step
// someone can forget.
//
// Deliberately unsupported: raw HTML, images, nested emphasis (emphasis inside emphasis keeps its
// markers as literal text rather than guessing which way the nesting went), footnotes, task lists.
// A model's answer loses nothing from that list; the parser gains a body a reviewer can read whole.

export interface MDText {
  kind: 'text';
  text: string;
}
export interface MDCode {
  kind: 'code';
  text: string;
}
export interface MDLink {
  kind: 'link';
  text: string;
  url: string;
}
export type MDSimple = MDText | MDCode | MDLink;
export interface MDStrong {
  kind: 'strong';
  children: MDSimple[];
}
export interface MDEm {
  kind: 'em';
  children: MDSimple[];
}
export type MDInline = MDSimple | MDStrong | MDEm;
export interface MDListItem {
  inline: MDInline[];
  subs: MDInline[][];
}
export type MDAlign = 'left' | 'center' | 'right';
export type MDBlock =
  | { kind: 'para'; inline: MDInline[] }
  | { kind: 'heading'; level: number; inline: MDInline[] }
  | { kind: 'list'; ordered: boolean; items: MDListItem[] }
  | { kind: 'quote'; lines: MDInline[][] }
  | { kind: 'code'; lang: string; text: string }
  | { kind: 'hr' }
  | { kind: 'table'; header: MDInline[][]; aligns: MDAlign[]; rows: MDInline[][][] };

// Backslash escapes are parked behind a NUL sentinel: the scanner then never sees the escaped
// character as a delimiter, and the character itself lands in the text node verbatim.
const ESC = String.fromCharCode(0);

const FENCE_RE = /^ {0,3}(`{3,}|~{3,})\s*([A-Za-z0-9_+-]*)\s*$/;
const HEADING_RE = /^ {0,3}(#{1,6})\s+(.+)$/;
const HR_RE = /^ {0,3}([-*_])[ \t]*\1[ \t]*\1(?:[ \t]*\1)*[ \t]*$/;
const LIST_RE = /^( *)([-*+]|\d+[.)]) +(.*)$/;
const QUOTE_RE = /^ {0,3}> ?(.*)$/;
const TABLE_SEP_RE = /^ {0,3}\|?[ \t]*:?-+:?[ \t]*(?:\|[ \t]*:?-+:?[ \t]*)*\|?[ \t]*$/;
const LINK_RE = /^\[([^\]]*)\]\(([^)\s]*)\)/;

function parkEscapes(src: string): string {
  return src.replace(/\\([\\`*_[\]()+#.\-!>~|])/g, ESC + '$1');
}

function isHttpUrl(url: string): boolean {
  return /^https?:\/\//i.test(url);
}

function isHrLine(line: string): boolean {
  return HR_RE.test(line);
}

function isListItem(line: string): boolean {
  const m = LIST_RE.exec(line);
  return !!m && m[3] !== '';
}

function isTableStart(lines: string[], i: number): boolean {
  return lines[i].includes('|') && i + 1 < lines.length && TABLE_SEP_RE.test(lines[i + 1]) && lines[i + 1].includes('-');
}

function isBlockStart(lines: string[], i: number): boolean {
  const line = lines[i];
  return (
    /^\s*$/.test(line) ||
    FENCE_RE.test(line) ||
    HEADING_RE.test(line) ||
    isHrLine(line) ||
    isListItem(line) ||
    QUOTE_RE.test(line) ||
    isTableStart(lines, i)
  );
}

// --- inline layer -------------------------------------------------------------

function isWordChar(c: string | undefined): boolean {
  return !!c && /[A-Za-z0-9_]/.test(c);
}

// Sentence punctuation and an unbalanced closer do not belong to the bare URL an LLM wrote inline.
function urlEnd(src: string, from: number): number {
  let j = from;
  while (j < src.length && !/[\s<>"]/.test(src[j])) j++;
  while (j > from) {
    const last = src[j - 1];
    const body = src.slice(from, j);
    if (/[.,;:!?]/.test(last)) j--;
    else if (last === ')' && body.split(')').length > body.split('(').length) j--;
    else break;
  }
  return j;
}

// Index of the closing marker run, or -1. A single `*` delimiter may only close on a lone `*`, so
// emphasis skips over the `**` runs inside it; a `**` closes on any run of two or more. An escaped
// marker (parked behind ESC) never closes anything.
function findClose(src: string, from: number, marker: string, delim: number): number {
  let p = from;
  while (p < src.length) {
    if (src[p] !== marker || src[p - 1] === ESC) {
      p++;
      continue;
    }
    let run = 0;
    while (src[p + run] === marker) run++;
    const closes = delim === 1 ? run === 1 : run >= 2;
    if (closes && (marker === '*' || !isWordChar(src[p + run]))) return p;
    p += run;
  }
  return -1;
}

// One left-to-right pass per text run. The emphasis closer is chosen for the whole delimiter run
// that opened the span, which is what makes `*a **b** c*` one emphasis node with the inner markers
// left literal, rather than three nodes with stray stars between them.
function parseSegments(src: string, allowEmphasis: boolean): MDInline[] {
  const out: MDInline[] = [];
  let buf = '';
  const flush = () => {
    if (!buf) return;
    const prev = out[out.length - 1];
    if (prev && prev.kind === 'text') prev.text += buf;
    else out.push({ kind: 'text', text: buf });
    buf = '';
  };
  let p = 0;
  while (p < src.length) {
    const c = src[p];
    if (c === ESC) {
      buf += src[p + 1] ?? '';
      p += 2;
      continue;
    }
    if (c === '`') {
      let k = 0;
      while (src[p + k] === '`') k++;
      const close = src.indexOf('`'.repeat(k), p + k);
      if (close >= 0) {
        flush();
        out.push({ kind: 'code', text: src.slice(p + k, close) });
        p = close + k;
        continue;
      }
      buf += src.slice(p);
      break;
    }
    if (c === '!' && src[p + 1] === '[') {
      // An image is never drawn and never linkified: the whole construct stays visible as text,
      // so a planted image link cannot hide its target behind an icon.
      const m = LINK_RE.exec(src.slice(p + 1));
      if (m) {
        buf += '!' + m[0];
        p += 1 + m[0].length;
        continue;
      }
    }
    if (c === 'h' && /^https?:\/\//i.test(src.slice(p, p + 8)) && !isWordChar(src[p - 1]) && src[p - 1] !== ESC) {
      flush();
      const end = urlEnd(src, p);
      const url = src.slice(p, end);
      out.push({ kind: 'link', text: url, url });
      p = end;
      continue;
    }
    if (c === '[' && src[p - 1] !== ESC) {
      const m = LINK_RE.exec(src.slice(p));
      if (m && isHttpUrl(m[2])) {
        flush();
        out.push({ kind: 'link', text: m[1], url: m[2] });
        p += m[0].length;
        continue;
      }
      // Not a target we would ever open: brackets and URL all stay visible.
      buf += '[';
      p++;
      continue;
    }
    if (allowEmphasis && (c === '*' || c === '_') && src[p - 1] !== ESC) {
      let run = 0;
      while (src[p + run] === c) run++;
      const delim = run >= 2 ? 2 : 1;
      const boundaryOk = c === '*' || (!isWordChar(src[p - 1]) && !isWordChar(src[p + run]));
      const close = boundaryOk ? findClose(src, p + run, c, delim) : -1;
      if (close > 0) {
        flush();
        const children = parseSegments(src.slice(p + run, close), false) as MDSimple[];
        out.push(delim === 2 ? { kind: 'strong', children } : { kind: 'em', children });
        p = close + delim;
        continue;
      }
      buf += src.slice(p, p + run);
      p += run;
      continue;
    }
    buf += c;
    p++;
  }
  flush();
  return out;
}

function parseInline(text: string): MDInline[] {
  if (!text) return [];
  return parseSegments(parkEscapes(text), true);
}

// --- block layer --------------------------------------------------------------

function splitCells(line: string): string[] {
  let s = line.trim();
  if (s.startsWith('|')) s = s.slice(1);
  if (s.endsWith('|')) s = s.slice(0, -1);
  return s.split('|').map((c) => c.trim());
}

function alignsOf(sepLine: string): MDAlign[] {
  return splitCells(sepLine).map((cell) => {
    const left = cell.startsWith(':');
    const right = cell.endsWith(':');
    if (left && right) return 'center';
    if (right) return 'right';
    return 'left';
  });
}

function parseFence(lines: string[], start: number): { block: MDBlock; next: number } {
  const open = FENCE_RE.exec(lines[start])!;
  const marker = open[1][0];
  const minLen = open[1].length;
  const body: string[] = [];
  let i = start + 1;
  for (; i < lines.length; i++) {
    if (new RegExp('^ {0,3}' + marker.repeat(minLen) + marker + '*[ \t]*$').test(lines[i])) break;
    body.push(lines[i]);
  }
  return { block: { kind: 'code', lang: open[2].toLowerCase(), text: body.join('\n') }, next: i + 1 };
}

// One nesting level is honoured (an indented bullet becomes a sub-item of the item above it);
// deeper indentation reads as a continuation line of its item. That covers what model answers
// actually contain, and it keeps the renderer's template nesting bounded.
function parseList(lines: string[], start: number): { block: MDBlock; next: number } {
  const open = LIST_RE.exec(lines[start])!;
  const baseIndent = open[1].length;
  const ordered = /\d/.test(open[2]);
  const items: MDListItem[] = [];
  let i = start;
  while (i < lines.length) {
    const m = LIST_RE.exec(lines[i]);
    if (!m || m[3] === '' || /\d/.test(m[2]) !== ordered) break;
    const indent = m[1].length;
    if (i > start && indent > baseIndent) {
      items[items.length - 1].subs.push(parseInline(m[3]));
      i++;
      continue;
    }
    items.push({ inline: parseInline(m[3]), subs: [] });
    i++;
    while (
      i < lines.length &&
      !LIST_RE.test(lines[i]) &&
      !/^\s*$/.test(lines[i]) &&
      lines[i].startsWith(' '.repeat(indent + 1))
    ) {
      const target = items[items.length - 1];
      const leaf = target.inline[target.inline.length - 1];
      if (leaf && leaf.kind === 'text') leaf.text += '\n' + lines[i].trim();
      else target.inline.push({ kind: 'text', text: '\n' + lines[i].trim() });
      i++;
    }
  }
  return { block: { kind: 'list', ordered, items }, next: i };
}

function parseTable(lines: string[], start: number): { block: MDBlock; next: number } {
  const header = splitCells(lines[start]).map(parseInline);
  const aligns = alignsOf(lines[start + 1]);
  const rows: MDInline[][][] = [];
  let i = start + 2;
  while (i < lines.length && lines[i].includes('|') && !/^\s*$/.test(lines[i])) {
    rows.push(splitCells(lines[i]).map(parseInline));
    i++;
  }
  return { block: { kind: 'table', header, aligns, rows }, next: i };
}

export function parseMarkdown(src: string): MDBlock[] {
  const lines = src.replace(/\r\n/g, '\n').split('\n');
  const blocks: MDBlock[] = [];
  let i = 0;
  while (i < lines.length) {
    const line = lines[i];
    if (/^\s*$/.test(line)) {
      i++;
      continue;
    }
    if (FENCE_RE.test(line)) {
      const r = parseFence(lines, i);
      blocks.push(r.block);
      i = r.next;
      continue;
    }
    const h = HEADING_RE.exec(line);
    if (h) {
      blocks.push({ kind: 'heading', level: h[1].length, inline: parseInline(h[2].trim()) });
      i++;
      continue;
    }
    if (isHrLine(line)) {
      blocks.push({ kind: 'hr' });
      i++;
      continue;
    }
    if (isListItem(line)) {
      const r = parseList(lines, i);
      blocks.push(r.block);
      i = r.next;
      continue;
    }
    if (QUOTE_RE.test(line)) {
      const quoted: MDInline[][] = [];
      while (i < lines.length && QUOTE_RE.test(lines[i])) {
        quoted.push(parseInline(QUOTE_RE.exec(lines[i])![1]));
        i++;
      }
      blocks.push({ kind: 'quote', lines: quoted });
      continue;
    }
    if (isTableStart(lines, i)) {
      const r = parseTable(lines, i);
      blocks.push(r.block);
      i = r.next;
      continue;
    }
    const para: string[] = [line];
    i++;
    while (i < lines.length && !isBlockStart(lines, i)) {
      para.push(lines[i]);
      i++;
    }
    blocks.push({ kind: 'para', inline: parseInline(para.join('\n')) });
  }
  return blocks;
}
