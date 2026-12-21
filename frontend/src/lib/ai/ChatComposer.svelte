<!-- One line of input plus whatever the last send had to say about itself. -->
<script lang="ts">
  import { createEventDispatcher } from 'svelte';
  import { t } from '../../i18n/messages';
  import { CornerDownLeft, Square } from 'lucide-svelte';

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
  <div class="field">
    <textarea
      rows="3"
      bind:value={text}
      on:keydown={onKeydown}
      placeholder={$t('ai.panel.placeholder')}
      aria-label={$t('ai.panel.placeholder')}
    ></textarea>
    {#if busy}
      <button
        class="field-btn stop"
        type="button"
        title={$t('ai.panel.stop')}
        aria-label={$t('ai.panel.stop')}
        on:click={() => dispatch('stop')}
      >
        <Square size={14} />
      </button>
    {:else}
      <button
        class="field-btn send"
        type="button"
        disabled={!text.trim()}
        title={$t('ai.panel.send')}
        aria-label={$t('ai.panel.send')}
        on:click={submit}
      >
        <!-- The Enter key glyph, not a paper plane: the button does exactly what the key the
             glyph depicts already does. -->
        <CornerDownLeft size={14} />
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
  .field {
    position: relative;
    /* The textarea used to be a stretched flex child of the composer; inside a plain block
       .field it would collapse to the browser's default width, stranding the button far from
       the text. Restore the stretch here. */
    display: flex;
    flex-direction: column;
  }
  textarea {
    /* The in-field button owns the bottom-right corner, which is where the native resize grip
       lives; leaving vertical resizing on would leave a handle the user can only half-grab
       beneath the button. The box keeps its rows and min-height instead of dragging. */
    resize: none;
    min-height: 3em;
    font-family: var(--font-ui);
    /* The button floats over the bottom-right corner of the box; the padding is what keeps typed
       text clear of it - a textarea cannot wrap lines around an element, so the text stops short. */
    padding-right: 36px;
  }
  .field-btn {
    position: absolute;
    right: 6px;
    bottom: 6px;
    display: inline-flex;
    align-items: center;
    justify-content: center;
    width: 26px;
    height: 26px;
    padding: 0;
    border: 1px solid var(--border-color);
    border-radius: 6px;
    background: var(--bg-input);
    color: var(--text-bright);
    cursor: pointer;
  }
  .field-btn:hover:not(:disabled) {
    color: var(--accent);
    border-color: var(--accent);
  }
  .field-btn:disabled {
    opacity: 0.5;
    cursor: default;
  }
  .field-btn.stop {
    color: var(--danger);
  }
</style>
