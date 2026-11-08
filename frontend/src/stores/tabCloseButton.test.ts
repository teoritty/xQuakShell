import { normalizeTabCloseButtonMode } from './tabCloseButton';

function assert(cond: boolean, msg: string) {
  if (!cond) throw new Error(msg);
}

const cases: [unknown, string, string][] = [
  ['always', 'always', 'the one non-default mode survives'],
  ['hover', 'hover', 'the default mode is kept'],
  [undefined, 'hover', 'settings from a build without the field keep hover-only buttons'],
  ['', 'hover', 'an empty value falls back to the default'],
  ['Always', 'hover', 'matching is exact, like the Go side'],
  ['never', 'hover', 'an unknown mode must not hide the close button entirely'],
];

for (const [input, want, why] of cases) {
  const got = normalizeTabCloseButtonMode(input);
  assert(got === want, `normalizeTabCloseButtonMode(${JSON.stringify(input)}) = ${got}, want ${want}; ${why}`);
}

console.log('tabCloseButton: all tests passed');
