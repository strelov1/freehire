<script lang="ts">
  import { realityBadge } from '#lib/reality.js';
  import type { Reality } from '#lib/generated/contracts.js';
  import { cn } from '#lib/ui/index.js';

  // Surfaces the job-reality signal as a facts-backed badge: nothing for a fresh or
  // unclassified job, a muted age chip for a stale one, a warning-toned "Likely evergreen"
  // for a converged one. It states facts (in the chip label and the hover tooltip, and
  // inline when `detailed`), never a bare accusation. `detailed` renders complementary
  // facts beside the chip on the job detail page — deliberately NOT the age, which the
  // chip already carries, so "Open N days" never reads twice in a row.
  //
  // Nor the posting date. It used to add a "posting dated N ago" note here, which on the
  // detail page landed on the same line as that page's own posting date and printed the
  // identical phrase twice; the contrast that note existed to draw — a long-open role whose
  // source rewrites its date every crawl — is already visible in the age chip standing
  // beside the date.
  let {
    reality,
    detailed = false,
    plain = false,
  }: {
    reality?: Reality | null;
    detailed?: boolean;
    /** Neutral facts as plain text (a job card's meta line); a warning keeps its pill. */
    plain?: boolean;
  } = $props();

  const badge = $derived(realityBadge(reality));
  const detail = $derived(badge?.evidence ?? []);

  const toneClass: Record<'warn' | 'muted', string> = {
    warn: 'border-warning/40 bg-warning/10 text-warning-strong',
    muted: 'border-border text-muted-foreground',
  };
</script>

{#if badge}
  <span class="inline-flex items-center gap-1.5">
    <span
      title={badge.tooltip}
      class={
        plain && badge.tone === 'muted'
          ? 'text-xs font-medium text-muted-foreground'
          : cn(
              'inline-flex shrink-0 items-center whitespace-nowrap rounded-md border px-2 py-0.5 text-xs font-medium',
              toneClass[badge.tone],
            )
      }
    >
      {badge.label}
    </span>
    {#if detailed && detail.length > 0}
      <!-- Each fact is one unbreakable unit, so a narrow column wraps BETWEEN them
         instead of splitting "posting date / refreshed" mid-phrase. The gap alone
         separates them: no " · " between the facts. -->
      <span class="flex min-w-0 flex-wrap gap-x-3 text-xs text-muted-foreground">
        {#each detail as part (part)}
          <span class="whitespace-nowrap">{part}</span>
        {/each}
      </span>
    {/if}
  </span>
{/if}
