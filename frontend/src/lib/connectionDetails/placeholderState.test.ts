// The empty Connection panel decides its own visibility; the component just
// feeds it state. These cases pin the regression the engaged flag fixes:
// opening a connection panel spends the invitation, closing that panel must
// not bring the placeholder back.
import { placeholderVisible } from './placeholderState';

function assert(c: boolean, m: string) {
  if (!c) throw new Error(m);
}

assert(
  placeholderVisible({ dismissed: false, engaged: false, hasDetails: false, hasNodeTarget: false }),
  'nothing selected: the placeholder shows',
);
assert(
  !placeholderVisible({ dismissed: false, engaged: false, hasDetails: true, hasNodeTarget: false }),
  'a connection panel owns the slot: the placeholder hides',
);
assert(
  !placeholderVisible({ dismissed: false, engaged: true, hasDetails: false, hasNodeTarget: false }),
  'the connection panel was opened and closed: the placeholder must not return',
);
assert(
  !placeholderVisible({ dismissed: true, engaged: false, hasDetails: false, hasNodeTarget: false }),
  'a dismissed placeholder stays hidden',
);
assert(
  !placeholderVisible({ dismissed: false, engaged: false, hasDetails: false, hasNodeTarget: true }),
  'a discovery-node panel takes the slot: the placeholder yields',
);
assert(
  placeholderVisible({ dismissed: false, engaged: false, hasDetails: false, hasNodeTarget: false }) &&
    !placeholderVisible({ dismissed: false, engaged: true, hasDetails: false, hasNodeTarget: false }),
  'engagement is one-way: the placeholder does not re-arm when the slot empties again',
);
assert(
  !placeholderVisible({ dismissed: true, engaged: false, hasDetails: true, hasNodeTarget: false }),
  'dismissed wins even with a panel open (harmless, but the conjunction order must not flip)',
);

console.log('placeholderState.test passed');
