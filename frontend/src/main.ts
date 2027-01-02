import '@xterm/xterm/css/xterm.css'
import './style.css'
import { mount } from 'svelte'
import App from './App.svelte'
import { initLocale } from './i18n/apply'
import { applyUiTheme, readStoredUiTheme } from './lib/uiTheme'

// Svelte 5 removed the `new Component({ target })` constructor. mount() is its
// replacement and the only part of this codebase the compiler change reached -
// everything else runs unaltered in legacy mode.
// The language and the palette are loaded before the app mounts, not after. Mounting
// first would draw one untranslated default-themed frame, and the screen that frame
// shows is the master password prompt - the one screen whose language and whose
// AMOLED palette the user cannot get out of the vault in time to ask for.
applyUiTheme(readStoredUiTheme())
await initLocale()

const app = mount(App, {
  target: document.getElementById('app')!
})

export default app
