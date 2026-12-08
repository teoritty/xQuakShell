<!-- One line of input plus whatever the last send had to say about itself. -->
<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import { t } from '../../i18n/messages';
  import { Send, Square } from 'lucide-svelte';

  /** True while a turn is in flight: the button becomes Stop and the field stops accepting sends. */
  export let busy = false;
  /** The backend's own sentence about the last failed send, or empty. */
  export let error = '';

  const dispatch = createEventDispatcher<{ send: string; stop: void }>();

  let text = '';

  function submit() {
    const value = text.trim();
    if (!value || busy) return;
    // Cleared before the send, not after it: the turn runs for as long as the model keeps calling
    // tools, and a field that kept the question until then could not be used for the next one.
    text = '';
    dispatch('send', value);
  }

  // Enter sends, Shift+Enter adds a line. A chat field that needs a click for every question is
  // the one thing every other chat input has already taught people not to expect.
  function onKeydown(event: KeyboardEvent) {
    if (event.key !== 'Enter' || event.shiftKey) return;
    event.preventDefault();
    submit();
  }
</script>

<div class="composer">
  {#if error}
    <p class="error" role="alert">{error}</p>
  {/if}
  <textarea
    rows="3"
    bind:value={text}
    on:keydown={onKeydown}
    placeholder={$t('ai.panel.placeholder')}
    aria-label={$t('ai.panel.placeholder')}
  ></textarea>
  <div class="actions">
    {#if busy}
      <button class="secondary stop" type="button" on:click={() => dispatch('stop')}>
        <Square size={13} />
        {$t('ai.panel.stop')}
      </button>
    {:else}
      <button class="primary send" type="button" disabled={!text.trim()} on:click={submit}>
        <Send size={13} />
        {$t('ai.panel.send')}
      </button>
    {/if}
  </div>
</div>

<style>
  .composer {
    display: flex;
    flex-direction: column;
    gap: 6px;
    padding: 8px 10px;
    border-top: 1px solid var(--border-color);
  }
  .error {
    margin: 0;
    font-size: 12px;
    color: var(--danger);
  }
  /* The global form rules already size and skin the field; a chat box only needs to grow. */
  textarea {
    resize: vertical;
    min-height: 3em;
    font-family: var(--font-ui);
  }
  .actions {
    display: flex;
    justify-content: flex-end;
  }
  .send,
  .stop {
    display: inline-flex;
    align-items: center;
    gap: 6px;
  }
</style>
