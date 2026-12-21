// The empty Connection panel decides its own visibility. engaged is sticky:
// once a real connection panel has opened this run, the invitation has been
// answered, and closing that panel must not resurrect the placeholder - the
// connection the user opened replaces it for the rest of the session.
export interface PlaceholderState {
  /** The placeholder's own close button was used. */
  dismissed: boolean;
  /** A connection panel has been open at least once this run. */
  engaged: boolean;
  /** A connection owns the details slot right now. */
  hasDetails: boolean;
  /** A discovery-node panel owns the details slot right now. */
  hasNodeTarget: boolean;
}

export function placeholderVisible(s: PlaceholderState): boolean {
  return !s.dismissed && !s.engaged && !s.hasDetails && !s.hasNodeTarget;
}
