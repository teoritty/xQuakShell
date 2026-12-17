// The "today" label boundary for the chat history dialog. The dates are built in local time and
// serialized, because that is exactly the round trip at render time (an RFC3339 stamp parsed back
// in the viewer's zone); pinning UTC literals instead would assert an offset this application
// never compares in.
import assert from 'node:assert/strict';
import { isSameCalendarDay } from './chatDates';

const noon = new Date(2026, 10, 11, 12, 0, 0);

assert.equal(
  isSameCalendarDay(new Date(2026, 10, 11, 0, 0, 0).toISOString(), noon),
  true,
  'the first minute of the day is today'
);
assert.equal(
  isSameCalendarDay(new Date(2026, 10, 11, 23, 59, 0).toISOString(), noon),
  true,
  'the last minute of the day is still today'
);
assert.equal(
  isSameCalendarDay(new Date(2026, 10, 12, 0, 1, 0).toISOString(), noon),
  false,
  'a minute past midnight is not today: the boundary is the calendar day in view, not a 24h window'
);
assert.equal(
  isSameCalendarDay(new Date(2025, 10, 11, 12, 0, 0).toISOString(), noon),
  false,
  'the same month and day in another year is not today'
);
assert.equal(isSameCalendarDay('not a date', noon), false, 'an unparseable stamp is not today, and does not throw');
assert.equal(isSameCalendarDay('', noon), false, 'an empty stamp is not today');

console.log('chatDates.test.ts passed');
