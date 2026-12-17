// The markdown parser behind the AI panel. Model answers are untrusted text drawn next to live
// Wails bindings, so the parser's contract is "formatting only": it never interprets HTML, never
// linkifies a non-http(s) scheme, and every character it does not format survives verbatim.
// These assertions walk one construct at a time and name the invariant in the message, so a
// failure says which shape broke.
import {
  parseMarkdown,
  type MDBlock,
  type MDCode,
  type MDInline,
  type MDLink,
  type MDSimple,
  type MDText,
} from './markdown';

function assert(c: boolean, m: string) {
  if (!c) throw new Error(m);
}

// The t/code/link helpers return the narrow kinds so they also fit the MDSimple[] slots that
// strong() and em() take; the para/list/quote helpers widen to MDInline[] on purpose.
function t(text: string): MDText {
  return { kind: 'text', text };
}
function code(text: string): MDCode {
  return { kind: 'code', text };
}
function link(text: string, url: string): MDLink {
  return { kind: 'link', text, url };
}
function strong(children: MDSimple[]): MDInline {
  return { kind: 'strong', children };
}
function em(children: MDSimple[]): MDInline {
  return { kind: 'em', children };
}
function para(inline: MDInline[]): MDBlock {
  return { kind: 'para', inline };
}

function eq(a: unknown, b: unknown, m: string) {
  assert(JSON.stringify(a) === JSON.stringify(b), `${m}\n  got:  ${JSON.stringify(a)}\n  want: ${JSON.stringify(b)}`);
}

function run() {
  // --- empty and plain text ---
  eq(parseMarkdown(''), [], 'an empty answer renders nothing');
  eq(parseMarkdown('just words'), [para([t('just words')])], 'plain text is one paragraph');
  eq(parseMarkdown('two\nlines'), [para([t('two\nlines')])], 'soft line breaks stay inside the paragraph');

  // --- HTML is content, never markup ---
  eq(
    parseMarkdown('<script>alert(1)</script>'),
    [para([t('<script>alert(1)</script>')])],
    'raw HTML is plain text: the renderer must receive it as data and escape it via interpolation'
  );

  // --- headings ---
  eq(parseMarkdown('# Title'), [{ kind: 'heading', level: 1, inline: [t('Title')] }], 'level-1 heading');
  eq(parseMarkdown('### Notes: **now**'), [{ kind: 'heading', level: 3, inline: [t('Notes: '), strong([t('now')])] }], 'heading carries inline markup');
  eq(parseMarkdown('####### seven'), [para([t('####### seven')])], 'seven hashes is not a heading (levels stop at 6)');
  eq(parseMarkdown('#NoSpace'), [para([t('#NoSpace')])], 'a heading needs the space after the hashes');

  // --- fenced code ---
  eq(parseMarkdown('```sh\nls -la\n```'), [{ kind: 'code', lang: 'sh', text: 'ls -la' }], 'fenced block keeps its text verbatim');
  eq(parseMarkdown('```\n**not bold**\n```'), [{ kind: 'code', lang: '', text: '**not bold**' }], 'inside a fence, emphasis markers are literal');
  eq(parseMarkdown('~~~\na < b\n~~~'), [{ kind: 'code', lang: '', text: 'a < b' }], 'tilde fences work too');
  eq(parseMarkdown('```\na\nb'), [{ kind: 'code', lang: '', text: 'a\nb' }], 'an unterminated fence runs to the end of the answer');
  eq(parseMarkdown('before\n```\ncode\n```\nafter'), [para([t('before')]), { kind: 'code', lang: '', text: 'code' }, para([t('after')])], 'a fence splits surrounding prose');

  // --- horizontal rules vs lists ---
  eq(parseMarkdown('---'), [{ kind: 'hr' }], 'three dashes is a rule');
  eq(parseMarkdown('***'), [{ kind: 'hr' }], 'three stars is a rule');
  eq(parseMarkdown('- a'), [{ kind: 'list', ordered: false, items: [{ inline: [t('a')], subs: [] }] }], 'a single dash is a list, not a rule');

  // --- lists ---
  eq(
    parseMarkdown('- one\n- two'),
    [{ kind: 'list', ordered: false, items: [{ inline: [t('one')], subs: [] }, { inline: [t('two')], subs: [] }] }],
    'consecutive bullets form one list'
  );
  eq(
    parseMarkdown('1. one\n2. two'),
    [{ kind: 'list', ordered: true, items: [{ inline: [t('one')], subs: [] }, { inline: [t('two')], subs: [] }] }],
    'numbered items mark the list ordered'
  );
  eq(
    parseMarkdown('- a\n  - b\n- c'),
    [{ kind: 'list', ordered: false, items: [{ inline: [t('a')], subs: [[t('b')]] }, { inline: [t('c')], subs: [] }] }],
    'an indented bullet nests one level under its parent'
  );
  eq(
    parseMarkdown('- a\n  b'),
    [{ kind: 'list', ordered: false, items: [{ inline: [t('a\nb')], subs: [] }] }],
    'an indented continuation line belongs to the item above it'
  );
  eq(
    parseMarkdown('- a\n\ntext'),
    [{ kind: 'list', ordered: false, items: [{ inline: [t('a')], subs: [] }] }, para([t('text')])],
    'a blank line ends the list'
  );
  eq(parseMarkdown('-'), [para([t('-')])], 'a bare dash with no content is not a list item');

  // --- quotes ---
  eq(
    parseMarkdown('> x\n> y'),
    [{ kind: 'quote', lines: [[t('x')], [t('y')]] }],
    'consecutive quoted lines stay one quote block, each line its own'
  );
  eq(parseMarkdown('> **b**'), [{ kind: 'quote', lines: [[strong([t('b')])]] }], 'quotes carry inline markup');

  // --- tables (GFM pipes) ---
  eq(
    parseMarkdown('| a | b |\n| --- | --- |\n| 1 | 2 |'),
    [
      {
        kind: 'table',
        header: [[t('a')], [t('b')]],
        aligns: ['left', 'left'],
        rows: [[[t('1')], [t('2')]]],
      },
    ],
    'a pipe line plus a separator line is a table with one row'
  );
  eq(
    parseMarkdown('h | i\n|:---|---:|\n1|2'),
    [
      {
        kind: 'table',
        header: [[t('h')], [t('i')]],
        aligns: ['left', 'right'],
        rows: [[[t('1')], [t('2')]]],
      },
    ],
    'separator colons carry alignment; outer pipes are optional'
  );
  eq(parseMarkdown('a | b'), [para([t('a | b')])], 'a pipe line without a separator line is just a paragraph');
  eq(parseMarkdown('| a | b |\n| --- | --- |\ntext'), [
    { kind: 'table', header: [[t('a')], [t('b')]], aligns: ['left', 'left'], rows: [] },
    para([t('text')]),
  ], 'a table ends at the first non-pipe line');

  // --- inline code ---
  eq(parseMarkdown('run `ls -la` now'), [para([t('run '), code('ls -la'), t(' now')])], 'a backtick span is code, verbatim');
  eq(parseMarkdown('`a *b* c`'), [para([code('a *b* c')])], 'emphasis inside a code span stays literal');
  eq(parseMarkdown('`a|b`'), [para([code('a|b')])], 'a pipe inside inline code is not a table cell break');

  // --- emphasis ---
  eq(parseMarkdown('**b**'), [para([strong([t('b')])])], 'double star is strong');
  eq(parseMarkdown('*i*'), [para([em([t('i')])])], 'single star is emphasis');
  eq(parseMarkdown('a_bc_ d'), [para([t('a_bc_ d')])], 'underscores inside a word (snake_case) are literal');
  eq(parseMarkdown('**a `c` b**'), [para([strong([t('a '), code('c'), t(' b')])])], 'strong may carry code and text');
  eq(parseMarkdown('**unbalanced'), [para([t('**unbalanced')])], 'an unclosed marker renders literally');
  eq(parseMarkdown('*a **b** c*'), [para([em([t('a **b** c')])])], 'emphasis inside emphasis is not stacked: inner markers stay literal');

  // --- links ---
  eq(parseMarkdown('see [docs](https://x.dev/a) now'), [para([t('see '), link('docs', 'https://x.dev/a'), t(' now')])], 'a markdown link becomes a link node');
  eq(parseMarkdown('[x](file:///etc/passwd)'), [para([t('[x](file:///etc/passwd)')])], 'a non-http(s) target is not linkified, it stays literal text');
  eq(parseMarkdown('go https://a.b/c. done'), [para([t('go '), link('https://a.b/c', 'https://a.b/c'), t('. done')])], 'a bare url linkifies; the sentence period does not join it');
  eq(parseMarkdown('![x](https://a.b/i.png)'), [para([t('![x](https://a.b/i.png)')])], 'an image is never drawn and never linkified: the construct stays visible');
  eq(parseMarkdown('(https://a.b/c)'), [para([t('('), link('https://a.b/c', 'https://a.b/c'), t(')')])], 'a url in parentheses: the closer does not join the url');

  // --- backslash escapes ---
  eq(parseMarkdown('\\*not em\\*'), [para([t('*not em*')])], 'backslash escapes suppress formatting');
  eq(parseMarkdown('C:\\Users'), [para([t('C:\\Users')])], 'a Windows path keeps its backslash: an unknown escape is literal');

  // --- blocks separated by blank lines keep their identity ---
  eq(
    parseMarkdown('# H\n\ntext\n\n- a\n- b\n\n> q'),
    [
      { kind: 'heading', level: 1, inline: [t('H')] },
      para([t('text')]),
      { kind: 'list', ordered: false, items: [{ inline: [t('a')], subs: [] }, { inline: [t('b')], subs: [] }] },
      { kind: 'quote', lines: [[t('q')]] },
    ],
    'one document mixes every block kind without confusing them'
  );

  console.log('markdown.test.ts passed');
}

// Synchronous: an assertion throw leaves tsx with a non-zero exit and the named failure.
run();
