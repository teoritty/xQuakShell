// Calendar-day comparison behind the history dialog's "today" label.
//
// Deliberately not Intl: the formatting itself is the browser's job at render time, and a unit
// test over Intl output would assert the test runner's locale, not this application's. What is
// worth pinning down is the day boundary - the comparison happens in the viewer's timezone, and
// a UTC-vs-local slip would label yesterday's chat "today" for anyone west of UTC, or tomorrow's
// "yesterday" east of it.

/** Whether an RFC3339 timestamp falls on the same calendar day as `now`, in the viewer's timezone. */
export function isSameCalendarDay(iso: string, now: Date): boolean {
  const then = new Date(iso);
  if (Number.isNaN(then.getTime())) return false;
  return (
    then.getFullYear() === now.getFullYear() &&
    then.getMonth() === now.getMonth() &&
    then.getDate() === now.getDate()
  );
}
