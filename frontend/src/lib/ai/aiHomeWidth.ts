/**
 * Width bounds for the window-less AI dock, kept out of the component so the arithmetic can be
 * tested without a DOM. Mirrors lib/sidebarWidth.ts: the dock is a fixed-width column at the
 * window's right edge, so its bounds have to be stated in pixels.
 */

/** The width the dock shipped with; also the width it starts at. */
export const DEFAULT_AI_HOME_WIDTH = 360;

/** The minimum the dock always had: narrower than this and transcript lines and the in-field
 *  composer button stop being usable. */
export const MIN_AI_HOME_WIDTH = 280;

/** The connection sidebar's ceiling: past it the dock is a second window, not a dock. */
const MAX_AI_HOME_WIDTH = 640;

export function clampAIHomeWidth(desired: number, viewportWidth: number): number {
  // Only NaN is special-cased, exactly as in sidebarWidth: an infinite width is a drag pinned to
  // an edge and clamps to the bound on that side like any other overshoot, while NaN is a
  // measurement that never happened - the width the dock shipped with is the safe answer for it.
  if (Number.isNaN(desired)) return DEFAULT_AI_HOME_WIDTH;
  const half = Number.isFinite(viewportWidth) ? Math.floor(viewportWidth / 2) : MAX_AI_HOME_WIDTH;
  const ceiling = Math.min(MAX_AI_HOME_WIDTH, half);
  // The floor applies after the ceiling, which settles the case where the two cross on a window
  // narrower than twice the minimum: the dock keeps its minimum and the window is the one that
  // has to give.
  return Math.max(MIN_AI_HOME_WIDTH, Math.min(ceiling, Math.round(desired)));
}
