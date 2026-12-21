import { DEFAULT_AI_HOME_WIDTH, MIN_AI_HOME_WIDTH, clampAIHomeWidth } from './aiHomeWidth';

function assert(cond: boolean, msg: string) {
  if (!cond) throw new Error(msg);
}

const WIDE = 1920;

// The shipped width is also the starting width, and it has to survive an untouched clamp.
assert(clampAIHomeWidth(DEFAULT_AI_HOME_WIDTH, WIDE) === 360, 'the shipped width survives a clamp');

// The floor is the width the layout was designed around; dragging never shaves past it.
assert(clampAIHomeWidth(MIN_AI_HOME_WIDTH, WIDE) === 280, 'the floor survives a clamp');
assert(clampAIHomeWidth(279, WIDE) === 280, 'one pixel under the floor is refused');
assert(clampAIHomeWidth(0, WIDE) === 280, 'dragging past the right edge stops at the floor');
assert(clampAIHomeWidth(-500, WIDE) === 280, 'a negative width stops at the floor');

// Widening is the whole point of the feature.
assert(clampAIHomeWidth(281, WIDE) === 281, 'one pixel over the floor is allowed');
assert(clampAIHomeWidth(420, WIDE) === 420, 'a width between the bounds is taken as given');
assert(clampAIHomeWidth(640, WIDE) === 640, 'the ceiling itself is allowed');
assert(clampAIHomeWidth(641, WIDE) === 640, 'one pixel over the ceiling is refused');
assert(clampAIHomeWidth(99999, WIDE) === 640, 'dragging past the left edge stops at the ceiling');

// Half the viewport, so the dock can never squeeze the session area out of existence.
assert(clampAIHomeWidth(640, 1000) === 500, 'the ceiling is half the viewport when that is smaller');
assert(clampAIHomeWidth(400, 1000) === 400, 'a width under half the viewport is untouched');
assert(clampAIHomeWidth(500, 900) === 450, 'the half-viewport ceiling tracks the window');

// Below twice the minimum the two bounds cross, and the floor has to win: the alternative is a
// dock narrower than the width it is documented never to go below.
assert(clampAIHomeWidth(400, 500) === 280, 'the floor beats a half-viewport ceiling under it');
assert(clampAIHomeWidth(280, 100) === 280, 'a viewport narrower than the dock still yields the floor');

// A fractional drag delta must not reach the DOM as a fractional pixel.
assert(clampAIHomeWidth(400.4, WIDE) === 400, 'a fractional width is rounded down');
assert(clampAIHomeWidth(400.6, WIDE) === 401, 'a fractional width is rounded up');

// Guards against arithmetic on a missing measurement rather than trusting the caller.
assert(clampAIHomeWidth(NaN, WIDE) === 360, 'NaN falls back to the shipped width');
assert(clampAIHomeWidth(Infinity, WIDE) === 640, 'an infinite width is still capped');
assert(clampAIHomeWidth(400, NaN) === 400, 'an unmeasurable viewport falls back to the fixed ceiling');

console.log('aiHomeWidth.test.ts: all passed');
