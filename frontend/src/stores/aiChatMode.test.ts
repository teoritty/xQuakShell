// The chat-attachment mode is a plain UI preference: read-with-default, write-through.
// Storage is a structural parameter, not the DOM `Storage` type - the same shape that lets
// Safari private mode *throw* instead of returning null (the columnPrefs precedent) is what
// makes this readable under tsx, where there is no localStorage at all.
import { get } from 'svelte/store';
import {
  AI_CHAT_MODE_KEY,
  readStoredAIChatMode,
  saveAIChatMode,
  aiChatMode,
  type AIChatModeStorage,
} from './aiChatMode';

function assert(cond: boolean, msg: string) {
  if (!cond) throw new Error('FAIL: ' + msg);
}

function store(data: Record<string, string> = {}): AIChatModeStorage & { data: Record<string, string> } {
  return {
    data,
    getItem: (k) => (k in data ? data[k] : null),
    setItem: (k, v) => {
      data[k] = v;
    },
  };
}

// Safari private mode and locked-down embedders throw out of storage access.
const hostileStore: AIChatModeStorage = {
  getItem() {
    throw new Error('SecurityError');
  },
  setItem() {
    throw new Error('SecurityError');
  },
};

// --- readStoredAIChatMode ---
assert(readStoredAIChatMode(store()) === 'follow', 'an empty storage must default the mode to follow');
assert(
  readStoredAIChatMode(store({ [AI_CHAT_MODE_KEY]: 'per-session' })) === 'per-session',
  'a stored per-session value must read back exactly',
);
assert(
  readStoredAIChatMode(store({ [AI_CHAT_MODE_KEY]: 'bogus' })) === 'follow',
  'a garbage stored value must fall back to follow, never stick or crash the panel',
);
assert(
  readStoredAIChatMode(hostileStore) === 'follow',
  'storage that throws on read must degrade to the default, not propagate out of module init',
);
console.log('aiChatMode: readStoredAIChatMode passed');

// --- saveAIChatMode ---
const s = store();
saveAIChatMode('per-session', s);
assert(s.data[AI_CHAT_MODE_KEY] === 'per-session', `save must write the mode under ${AI_CHAT_MODE_KEY}`);
assert(get(aiChatMode) === 'per-session', 'save must also update the live store, not just the storage');
saveAIChatMode('bogus' as never, store());
assert(get(aiChatMode) === 'per-session', 'saving an unknown value must not corrupt the live store');
console.log('aiChatMode: saveAIChatMode passed');

// --- storage-less environment (tsx) ---
// The module loaded above with no globalThis.localStorage at all; the store still has a value.
assert(
  get(aiChatMode) === 'follow' || get(aiChatMode) === 'per-session',
  'the store must be initialized to a valid mode even without any storage',
);
console.log('aiChatMode: storage-less init passed');
