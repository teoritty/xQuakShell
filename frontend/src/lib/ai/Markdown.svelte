<!-- Renders one model answer as markdown. The parsing lives in markdown.ts as data, and every
     block here is built from interpolated Svelte markup - there is no path from a model's text to
     raw HTML, which is the invariant aiPanelMarkup.test.ts keeps watch on for the whole panel. -->
<script lang="ts">
  import { parseMarkdown } from './markdown';
  import InlineRun from './InlineRun.svelte';
  export let text = '';
  $: blocks = parseMarkdown(text);
</script>

<div class="md">
  {#each blocks as block, bi (bi)}
    {#if block.kind === 'para'}
      <p class="md-para"><InlineRun inline={block.inline} /></p>
    {:else if block.kind === 'heading'}
      <div class="md-head md-h{Math.min(block.level, 4)}"><InlineRun inline={block.inline} /></div>
    {:else if block.kind === 'code'}
      <pre class="md-pre">{block.text}</pre>
    {:else if block.kind === 'list'}
      <ul class="md-list">
        {#each block.items as item, ii (ii)}
          <li>
            <InlineRun inline={item.inline} />
            {#if item.subs.length}
              <ul class="md-list md-sub">
                {#each item.subs as sub, si (si)}
                  <li><InlineRun inline={sub} /></li>
                {/each}
              </ul>
            {/if}
          </li>
        {/each}
      </ul>
    {:else if block.kind === 'quote'}
      <blockquote class="md-quote">
        {#each block.lines as line, li (li)}
          <div><InlineRun inline={line} /></div>
        {/each}
      </blockquote>
    {:else if block.kind === 'hr'}
      <hr class="md-hr" />
    {:else if block.kind === 'table'}
      <table class="md-table">
        <thead>
          <tr>
            {#each block.header as cell, ci (ci)}
              <th style="text-align: {block.aligns[ci] || 'left'}"><InlineRun inline={cell} /></th>
            {/each}
          </tr>
        </thead>
        <tbody>
          {#each block.rows as row, ri (ri)}
            <tr>
              {#each row as cell, ci (ci)}
                <td style="text-align: {block.aligns[ci] || 'left'}"><InlineRun inline={cell} /></td>
              {/each}
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  {/each}
</div>

<style>
  .md {
    display: flex;
    flex-direction: column;
    gap: 6px;
    font-family: inherit;
    color: var(--text-bright);
    word-break: break-word;
  }
  .md-para {
    margin: 0;
    white-space: pre-wrap;
    line-height: 1.45;
  }
  .md-head {
    font-weight: 600;
    color: var(--text-bright);
  }
  .md-h1 {
    font-size: 14px;
  }
  .md-h2 {
    font-size: 13px;
  }
  .md-h3,
  .md-h4 {
    font-size: 12px;
  }
  .md-pre {
    margin: 0;
    padding: 6px 8px;
    border: 1px solid var(--border-color);
    border-radius: 4px;
    background: var(--bg-tertiary);
    font-family: var(--font-mono, monospace);
    font-size: 11px;
    white-space: pre;
    overflow-x: auto;
  }
  .md-list {
    margin: 0;
    padding-left: 18px;
    display: flex;
    flex-direction: column;
    gap: 3px;
    line-height: 1.45;
  }
  .md-sub {
    margin-top: 3px;
  }
  .md-quote {
    margin: 0;
    padding: 2px 0 2px 8px;
    border-left: 2px solid var(--border-color);
    color: var(--text-secondary);
  }
  .md-hr {
    border: none;
    border-top: 1px solid var(--border-color);
    margin: 2px 0;
  }
  .md-table {
    border-collapse: collapse;
    font-size: 11px;
  }
  .md-table th,
  .md-table td {
    border: 1px solid var(--border-color);
    padding: 3px 6px;
  }
  .md-table th {
    color: var(--text-secondary);
  }
</style>
