<!-- One run of inline markdown nodes, rendered as plain interpolated markup. This is the only
     place the panel turns inline formatting into elements, and it never uses `{@html}`: model text
     is untrusted, the panel-wide ban in aiPanelMarkup.test.ts exists for exactly that reason, and
     a strong/em run re-enters this same component for its children - the parser guarantees the
     nesting stops after one level, so this recursion always terminates. -->
<script lang="ts">
  import { openExternal } from '../openExternal';
  import type { MDInline } from './markdown';
  // Self-import: Svelte 5 resolves a component's own name only through an explicit import, and the
  // strong/em branches above render their children through this same component.
  import InlineRun from './InlineRun.svelte';
  export let inline: MDInline[] = [];
</script>

{#each inline as node, j (j)}
  {#if node.kind === 'code'}
    <code class="inline-code">{node.text}</code>
  {:else if node.kind === 'link'}
    <a
      class="md-link"
      href={node.url}
      rel="noopener noreferrer"
      on:click|preventDefault={() => openExternal(node.url)}
    >{node.text}</a>
  {:else if node.kind === 'strong'}
    <strong><InlineRun inline={node.children} /></strong>
  {:else if node.kind === 'em'}
    <em><InlineRun inline={node.children} /></em>
  {:else}
    {node.text}
  {/if}
{/each}

<style>
  .inline-code {
    padding: 0 3px;
    border: 1px solid var(--border-color);
    border-radius: 3px;
    background: var(--bg-tertiary);
    font-family: var(--font-mono, monospace);
    font-size: 11px;
  }
  .md-link {
    color: var(--accent);
    cursor: pointer;
  }
  .md-link:hover {
    text-decoration: underline;
  }
</style>
