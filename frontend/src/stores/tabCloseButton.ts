// When a tab draws its close button: only under the pointer, or always.
//
// A store rather than a prop because every tile's tab bar reads it, and the value changes from the
// Settings dialog while those bars are on screen. The modes mirror domain.TabCloseOnHover and
// domain.TabCloseAlways.
import { writable } from 'svelte/store';

export type TabCloseButtonMode = 'hover' | 'always';

export const TAB_CLOSE_BUTTON_MODES: readonly TabCloseButtonMode[] = ['hover', 'always'];

/**
 * Anything but 'always' is 'hover'. That is the behaviour every install had before the setting
 * existed, so a missing or unrecognised value must never hide the button or change the screen.
 */
export function normalizeTabCloseButtonMode(value: unknown): TabCloseButtonMode {
  return value === 'always' ? 'always' : 'hover';
}

export const tabCloseButtonMode = writable<TabCloseButtonMode>('hover');
