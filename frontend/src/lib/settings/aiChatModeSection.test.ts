// Source-scan pins for the chat-attachment mode control (the aiPanelMarkup idiom: tsx renders no
// DOM, so the invariants that a reviewer cannot keep noticing by hand are pinned in source).
// What must stay true: the control offers exactly the two modes, saves through saveAIChatMode,
// and is LOCKED while any chat door is open - the owner's rule that a mode flip may never act on
// a live render binding. The catalogues must carry the strings in every shipped language.
import { readFileSync } from 'node:fs';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

function assert(cond: boolean, msg: string): void {
  if (!cond) throw new Error('FAIL: ' + msg);
}

const HERE = dirname(fileURLToPath(import.meta.url));
const SRC = join(HERE, '..', '..');
const ROOT = join(SRC, '..', '..');

const section = readFileSync(join(HERE, 'AIChatModeSection.svelte'), 'utf8');

assert(
  /import \{[^}]*saveAIChatMode[^}]*\} from '..\/..\/stores\/aiChatMode'/.test(section),
  'the control saves through the preference store, never by touching localStorage itself',
);
assert(
  /import \{[^}]*canEditAIChatMode[^}]*\} from '..\/..\/stores\/aiPanelState'/.test(section),
  'the lock comes from the same stores the layout writes, so there is one truth about an open chat',
);
assert(/\$aiHomeOpen/.test(section) && /\$aiPanelOpenFor/.test(section), 'the lock reads both chat doors');
assert(/canEditAIChatMode\(\$aiHomeOpen, \$aiPanelOpenFor\)/.test(section), 'the disabled binding is the shared predicate');
assert(/saveAIChatMode\(/.test(section), 'a change writes through saveAIChatMode');
assert(
  /\$t\('settings\.ai\.chatMode\.follow'\)/.test(section) && /\$t\('settings\.ai\.chatMode\.perSession'\)/.test(section),
  'exactly the two modes are offered, through the message catalogue',
);
assert(/\$t\('settings\.ai\.chatMode\.locked'\)/.test(section), 'the locked state explains itself to the user');

const aiSection = readFileSync(join(HERE, 'AISection.svelte'), 'utf8');
assert(/<AIChatModeSection/.test(aiSection), 'the AI settings tab mounts the mode control');

const keys = ['settings.ai.chatMode.title', 'settings.ai.chatMode.follow', 'settings.ai.chatMode.perSession', 'settings.ai.chatMode.locked'];
for (const lang of ['en', 'ru']) {
  const catalog = JSON.parse(readFileSync(join(ROOT, 'internal', 'infra', 'locale', 'builtin', `${lang}.json`), 'utf8'));
  // The JSON files wrap their entries under a locale key; search any flat object for the keys.
  const flat = JSON.stringify(catalog);
  for (const k of keys) {
    assert(flat.includes(`"${k}"`), `${lang}.json must carry ${k} - a missing key shows the raw key in the UI`);
  }
}

console.log('aiChatModeSection.test.ts passed');
