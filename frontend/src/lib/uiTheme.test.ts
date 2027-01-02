import assert from 'node:assert';
import { applyUiTheme, normalizeUiTheme, readStoredUiTheme, UI_THEMES } from './uiTheme';

// A stored theme name reaches this code from the vault, which may have been written by
// a newer build or synced from another device. Only an exact known name may select a
// non-default palette; everything else has to land on the shipped one, never on an
// unstyled document.
assert.deepStrictEqual([...UI_THEMES], ['dark', 'amoled'], 'the palette names below must match the blocks style.css defines');
assert.strictEqual(normalizeUiTheme('dark'), 'dark');
assert.strictEqual(normalizeUiTheme('amoled'), 'amoled', 'amoled survives normalization');
for (const junk of ['', undefined, null, 'light', 'AMOLED']) {
  assert.strictEqual(normalizeUiTheme(junk), 'dark', `stored value ${JSON.stringify(junk)} must fall back to dark`);
}

// applyUiTheme touches the document root and dispatches on window; Node has neither, so
// the harness stands in for both. What the rest of the app depends on is exactly two
// facts: the data-theme attribute value style.css keys its override block on, and the
// detail payload the terminal listener reads.
{
  const dataset: Record<string, string> = {};
  (globalThis as any).document = { documentElement: { dataset } };
  const dispatched: Array<{ type: string; theme?: string }> = [];
  const store = new Map<string, string>();
  (globalThis as any).window = {
    dispatchEvent: (event: Event) => {
      dispatched.push({ type: event.type, theme: (event as CustomEvent<{ theme?: string }>).detail?.theme });
      return true;
    },
    localStorage: {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => void store.set(k, v),
    },
  };

  assert.strictEqual(readStoredUiTheme(), null, 'a fresh profile has no theme hint yet');

  applyUiTheme('amoled');
  assert.strictEqual(dataset.theme, 'amoled', 'data-theme carries the palette key style.css matches');
  assert.strictEqual(store.get('xqs.theme'), 'amoled', 'the mirror carries the theme the user just got');
  assert.strictEqual(dispatched.length, 1, 'the switch is announced exactly once per call');
  assert.strictEqual(dispatched[0].type, 'ui-theme-changed', 'the event xterm listens for must keep its name');
  assert.strictEqual(dispatched[0].theme, 'amoled', 'the detail carries the normalized theme, not the raw value');

  applyUiTheme('night-glow');
  assert.strictEqual(dataset.theme, 'dark', 'an unknown stored name repaints the default palette, not none');
  assert.strictEqual(dispatched[1].theme, 'dark', 'listeners are told the theme that actually got painted');
  assert.strictEqual(store.get('xqs.theme'), 'dark', 'the mirror holds the normalized theme, never a foreign name');

  // Startup reads the mirror back: exactly the value that was painted, so the password
  // screen of the next launch paints the palette the user last saw.
  assert.strictEqual(readStoredUiTheme(), 'dark', 'the mirror round-trips for the next first frame');
}

// A disabled or quota-exhausted storage must degrade to the shipped palette and must
// not break the paint itself - the mirror is a hint, the document root is the contract.
{
  (globalThis as any).window = {
    dispatchEvent: () => true,
    localStorage: {
      getItem: () => {
        throw new Error('storage disabled');
      },
      setItem: () => {
        throw new Error('storage disabled');
      },
    },
  };
  const dataset: Record<string, string> = {};
  (globalThis as any).document = { documentElement: { dataset } };
  assert.strictEqual(readStoredUiTheme(), null, 'unreadable storage reads as no hint, not as a crash');
  applyUiTheme('amoled');
  assert.strictEqual(dataset.theme, 'amoled', 'a failing mirror must not stop the palette from painting');
}

console.log('uiTheme.test.ts: all assertions passed');
