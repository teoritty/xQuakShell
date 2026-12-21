<script lang="ts">
  // A rotating Loader2 for a control whose work is in flight.
  //
  // lucide's Loader2 is a static glyph; every view that used it spun it with its own keyframes, so
  // a button that needs the same signal takes it from here instead of growing a fourth copy. The
  // rotation stops for users who ask the OS for reduced motion: the glyph alone still reads as
  // "working", and a spinning element is exactly what that setting exists to suppress.
  import { Loader2 } from 'lucide-svelte';

  export let size = 12;
</script>

<span class="busy-spinner" aria-hidden="true"><Loader2 {size} /></span>

<style>
  .busy-spinner {
    display: inline-flex;
    flex-shrink: 0;
    animation: busy-spinner-rotate 0.9s linear infinite;
  }

  @keyframes busy-spinner-rotate {
    to {
      transform: rotate(360deg);
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .busy-spinner {
      animation: none;
    }
  }
</style>
