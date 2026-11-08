import {defineConfig} from 'vite'
import {svelte} from '@sveltejs/vite-plugin-svelte'
import {resolve} from 'path'

// Three entry points, not one: index.html is the app, logviewer.html is the detachable debug log
// window and detached.html is a tab moved into its own window (ADR-024). The backend opens the
// last two as their own subprocesses with their own documents. Dropping any of them from this map
// silently stops building it - the app keeps working and that window serves a 404, which is a
// long way from its cause.
//
// `rollupOptions` still, on vite 8. Vite 8 bundles with rolldown rather than rollup and its
// build log now suggests `build.rolldownOptions`, but the old key remains supported and is what
// the vite docs still use for `input`. Left alone deliberately: renaming it buys nothing and
// this is the one config that decides whether the secondary windows exist.
export default defineConfig({
  plugins: [svelte()],
  build: {
    rollupOptions: {
      input: {
        main: resolve(__dirname, 'index.html'),
        logviewer: resolve(__dirname, 'logviewer.html'),
        detached: resolve(__dirname, 'detached.html'),
      },
    },
  },
})
