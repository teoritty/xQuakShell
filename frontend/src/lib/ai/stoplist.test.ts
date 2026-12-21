// The settings dialog's live preview has to agree with the broker's matcher: a preview that
// promises a pin the backend will not enforce (or hides one it will) teaches the wrong rule at
// the worst moment. These are the same cases the Go tests assert, kept in lockstep by hand.
import assert from 'node:assert/strict';
import { DEFAULT_ALWAYS_CONFIRM_COMMANDS, stoplistMatch } from './stoplist';

const pinned = ['rm -rf*'];

assert.equal(stoplistMatch(pinned, 'rm -rf /srv/app'), 'rm -rf*', 'the plain form is pinned');
assert.equal(stoplistMatch(pinned, 'sudo rm -rf /srv/app'), 'rm -rf*', 'the sudo form is pinned');
assert.equal(
  stoplistMatch(pinned, 'cd /tmp && rm -rf ~ && echo done'),
  'rm -rf*',
  'a chained command is pinned wherever the act sits in the line'
);
assert.equal(stoplistMatch(pinned, 'RM -RF /'), 'rm -rf*', 'case does not protect a pinned command');

assert.equal(stoplistMatch(pinned, 'rm -r /tmp/build'), null, 'an unrelated delete is not pinned');
assert.equal(stoplistMatch(pinned, 'tail -n 5 app.log'), null, 'reading is never pinned');

assert.equal(
  stoplistMatch(['dd *of=/dev/*'], 'dd if=/dev/zero of=/dev/sda bs=1M'),
  'dd *of=/dev/*',
  'the * wildcard spans spaces in a real dd command'
);
assert.equal(stoplistMatch(['mkfs.ext?'], 'mkfs.ext4 /dev/sdb1'), 'mkfs.ext?', '? matches one character');
assert.equal(stoplistMatch(['shutdown'], 'sudo shutdown -h now'), 'shutdown', 'a wildcard-less pattern is a substring match');

assert.equal(stoplistMatch(['', '   '], 'uptime'), null, 'blank patterns are skipped, not match-everything');
assert.equal(stoplistMatch([], 'rm -rf /'), null, 'an empty list pins nothing: that is the user’s explicit choice');

const defaults = [...DEFAULT_ALWAYS_CONFIRM_COMMANDS];
for (const probe of [
  ['rm -rf*', 'rm -rf /'],
  ['mkfs*', 'mkfs.ext4 /dev/sdb1'],
  ['dd *of=/dev/*', 'dd if=/dev/zero of=/dev/nvme0n1'],
  ['shutdown*', 'sudo shutdown -h now'],
  ['parted*', 'parted /dev/sda mklabel gpt'],
  ['format *', 'format C:'],
] as const) {
  assert.notEqual(stoplistMatch([probe[0]], probe[1]), null, `the default pattern ${probe[0]} matches its own example`);
}

console.log('stoplist.test.ts passed');
