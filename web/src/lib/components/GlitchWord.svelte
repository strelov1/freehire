<script lang="ts">
  import { onMount } from 'svelte';

  // A word that holds still, then shudders, flickers through scrambled glyphs and lands
  // as the next word in the list. The homepage headline uses it to say "every job" without
  // listing every kind of job: "tech" first, then the other specializations freehire carries.
  //
  // The first word is the only one in the document's text: the sr-only copy, which a screen
  // reader hears and a reader of the bare HTML (a crawler, reader mode, an agent) gets, so the
  // heading reads "Every tech job" once. The visible, cycling word is drawn by CSS from
  // `data-word`, which adds no text, on a span that is aria-hidden. Under
  // prefers-reduced-motion nothing moves: the first word simply stays.
  let { words }: { words: string[] } = $props();

  /** How long a word sits whole before it starts to glitch. */
  const HOLD_MS = 1200;
  /** The first swap comes sooner: the page has only just appeared, and a visitor should
   *  see the word move before their eye leaves the headline. */
  const FIRST_HOLD_MS = 400;
  /** How long the scramble lasts, and how often it re-rolls the glyphs. */
  const GLITCH_MS = 650;
  const FRAME_MS = 90;
  const GLYPHS = 'abcdefghijklmnopqrstuvwxyz#%&@$*+=?/<>01';

  const first = $derived(words[0] ?? '');
  let shown = $state('');
  let glitching = $state(false);

  function scramble(target: string, progress: number): string {
    // Letters lock in left to right as the glitch runs out, so the new word "resolves"
    // rather than snapping in at the end.
    const locked = Math.floor(target.length * progress);
    let out = '';
    for (let i = 0; i < target.length; i++) {
      out += i < locked ? target[i] : GLYPHS[Math.floor(Math.random() * GLYPHS.length)];
    }
    return out;
  }

  onMount(() => {
    const reducedMotion = matchMedia('(prefers-reduced-motion: reduce)');
    if (words.length < 2 || reducedMotion.matches) return;

    let index = 0;
    let timer: ReturnType<typeof setTimeout>;

    const glitchTo = (next: string) => {
      glitching = true;
      const start = performance.now();
      const tick = () => {
        if (reducedMotion.matches) {
          advance();
          return;
        }
        const progress = (performance.now() - start) / GLITCH_MS;
        if (progress >= 1) {
          shown = next;
          glitching = false;
          timer = setTimeout(advance, HOLD_MS);
          return;
        }
        shown = scramble(next, progress);
        timer = setTimeout(tick, FRAME_MS);
      };
      tick();
    };

    const advance = () => {
      // The visitor can turn reduced motion on after the page loaded, even mid-scramble:
      // settle on the first word and wait until it is switched off again.
      if (reducedMotion.matches) {
        index = 0;
        shown = '';
        glitching = false;
        timer = setTimeout(advance, HOLD_MS);
        return;
      }
      // A hidden tab keeps its timers but nobody sees them; wait it out instead of
      // burning frames in the background.
      if (document.hidden) {
        timer = setTimeout(advance, HOLD_MS);
        return;
      }
      index = (index + 1) % words.length;
      glitchTo(words[index] ?? first);
    };

    timer = setTimeout(advance, FIRST_HOLD_MS);
    return () => clearTimeout(timer);
  });
</script>

<span class="sr-only">{first}</span><span
  aria-hidden="true"
  class="glitch-word"
  class:glitching
  data-word={shown || first}
></span>

<style>
  .glitch-word {
    display: inline-block;
    white-space: nowrap;
  }

  .glitch-word::before {
    content: attr(data-word);
  }

  .glitching {
    animation:
      glitch-shake 180ms steps(2) infinite,
      glitch-flicker 320ms steps(3) infinite;
  }

  @keyframes glitch-shake {
    0% {
      transform: translate(0, 0) skewX(0deg);
    }
    25% {
      transform: translate(-2px, 1px) skewX(-6deg);
    }
    50% {
      transform: translate(2px, -1px) skewX(4deg);
    }
    75% {
      transform: translate(-1px, -1px) skewX(-2deg);
    }
    100% {
      transform: translate(1px, 1px) skewX(0deg);
    }
  }

  @keyframes glitch-flicker {
    0%,
    100% {
      opacity: 1;
    }
    40% {
      opacity: 0.35;
    }
    70% {
      opacity: 0.85;
    }
  }

  @media (prefers-reduced-motion: reduce) {
    .glitching {
      animation: none;
    }
  }
</style>
