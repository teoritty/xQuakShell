/**
 * The always-confirm stop-list, mirrored from the backend so the settings dialog can preview
 * what a pattern will catch before it is saved.
 *
 * The semantics here must stay a copy of domain.MatchesAlwaysConfirm: a pattern matches
 * somewhere inside the command, case-insensitively, with '*' for any run of characters and '?'
 * for one character, and a wildcard-less pattern is a plain substring. The preview being wrong
 * in either direction is worse than no preview - the user would learn the real rule only by
 * being asked (or not asked) at the wrong moment.
 */

/** Mirrors domain.DefaultAlwaysConfirmCommands. Keep the two lists in step. */
export const DEFAULT_ALWAYS_CONFIRM_COMMANDS: readonly string[] = [
  'rm -rf*',
  'rm -fr*',
  'mkfs*',
  'dd *of=/dev/*',
  'shutdown*',
  'reboot*',
  'poweroff*',
  'parted*',
  'format *',
];

/** Caps shown in the dialog; mirrors domain.aiStopListMaxPatterns and aiStopPatternMaxRunes. */
export const STOP_LIST_MAX_PATTERNS = 100;
export const STOP_PATTERN_MAX_CHARS = 120;

/** Mirrors domain.AISystemPromptMaxRunes: the prompt rides on every turn, so the cap is a cost cap. */
export const SYSTEM_PROMPT_MAX_CHARS = 4000;

/**
 * Returns the pattern that pins the command, or null when nothing pins it. Blank patterns are
 * skipped exactly as the backend skips them, so the preview never shows a pin the broker will
 * ignore.
 */
export function stoplistMatch(patterns: readonly string[], command: string): string | null {
  const lowered = command.toLowerCase();
  for (const raw of patterns) {
    const pattern = raw.trim();
    if (!pattern) continue;
    if (patternRegExp(pattern).test(lowered)) return pattern;
  }
  return null;
}

function patternRegExp(pattern: string): RegExp {
  const body = pattern
    .toLowerCase()
    .split(/([*?])/)
    .map((part, i) => (i % 2 === 1 ? (part === '*' ? '[\\s\\S]*' : '.') : escapeRegExp(part)))
    .join('');
  return new RegExp(`[\\s\\S]*${body}[\\s\\S]*`);
}

function escapeRegExp(s: string): string {
  return s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&');
}
