// Entry point of a detached window (ADR-024): one tab, moved out of the main window into its own
// process. It is a third document beside index.html and logviewer.html, mounted the same way.
import '@xterm/xterm/css/xterm.css';
import '../style.css';
import { mount } from 'svelte';
import DetachedRoot from './DetachedRoot.svelte';
import { initLocale } from '../i18n/apply';

// The language is loaded before mounting for the reason src/main.ts gives; the vault's setting
// then arrives through applyAppearanceSettings once the root asks the main process for it.
await initLocale();

const app = mount(DetachedRoot, { target: document.getElementById('app')! });
export default app;
