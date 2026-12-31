<script lang="ts" module>
  import type { Cell } from '#lib/compare.js';
  import type { Pathname } from '#lib/pathname.js';

  export type MatrixColumn = {
    name: string;
    /** The column's own comparison page, linked from its heading on the hub. */
    href?: Pathname;
    cells: Record<string, Cell>;
    /** The footnote number of each source key, and the id prefix the numbers link to. */
    footnotes?: { numbers: Record<string, number>; anchor: string };
  };
</script>

<script lang="ts">
  import { MARK_LABEL, ROW_LABEL } from '#lib/compare.js';
  import { resolvePathname } from '#lib/pathname.js';
  import { cn, tableVariants } from '#lib/ui/index.js';
  import CompareFootnotes from './CompareFootnotes.svelte';
  import CompareMark from './CompareMark.svelte';

  // One table for the hub (six products, a few rows) and for each comparison page (two
  // products, every row). Rows are features, columns are products, so a reader compares
  // across a line, and the fixed layout gives every product the same width whatever its
  // cells say. `wide` keeps the six-column hub readable on a phone: the table scrolls
  // sideways under a pinned first column instead of crushing every cell to a word.
  // `labels` names the rows; the job search comparisons use the default, the job API
  // comparison brings its own.
  let {
    rows,
    columns,
    wide = false,
    labels = ROW_LABEL,
  }: { rows: string[]; columns: MatrixColumn[]; wide?: boolean; labels?: Record<string, string> } = $props();

  const slots = tableVariants();

  // A cell links to the page on this site that explains it, or (for the code) to the
  // repository, in a new tab. Other companies' pages are never linked.
  const isOutside = (href: NonNullable<Cell['href']>): href is `https://${string}` => href.startsWith('https://');
  const pinned = $derived(wide ? 'sticky left-0 z-10 bg-background' : '');
</script>

<!-- `relative` keeps the screen-reader-only labels inside the scroll box; without it they
     widen the whole page on a phone. -->
<div class="relative w-full overflow-x-auto rounded-lg border border-border">
  <table class={cn(slots.base(), 'table-fixed', wide && 'min-w-5xl')}>
    <thead class={slots.thead()}>
      <tr class="border-b border-border">
        <th scope="col" class={cn(slots.th(), pinned, 'w-28 sm:w-44')}><span class="sr-only">Feature</span></th>
        {#each columns as column (column.name)}
          <th scope="col" class={cn(slots.th(), 'align-bottom text-foreground')}>
            {#if column.href}
              <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- resolvePathname calls SvelteKit resolve for this typed path -->
              <a href={resolvePathname(column.href)} class="font-semibold hover:underline">{column.name}</a>
            {:else}
              <span class="font-semibold">{column.name}</span>
            {/if}
          </th>
        {/each}
      </tr>
    </thead>
    <tbody class={slots.tbody()}>
      {#each rows as key (key)}
        <tr class="border-b border-border">
          <th scope="row" class={cn(slots.td(), pinned, 'text-left align-top text-sm font-medium')}>{labels[key]}</th>
          {#each columns as column (column.name)}
            {@const cell = column.cells[key]}
            <td class={cn(slots.td(), 'align-top')}>
              {#if cell}
                <div class="flex flex-col gap-1">
                  {#if cell.mark}<CompareMark mark={cell.mark} />{/if}
                  <!-- A cell whose words only repeat its mark ("No", "Not found") shows the mark alone.
                       The footnotes sit outside the hidden words, so their numbers stay visible. -->
                  <span class="text-sm leading-relaxed">
                    <span class={cn(cell.mark && cell.text === MARK_LABEL[cell.mark] && 'sr-only')}>
                      {#if cell.href && isOutside(cell.href)}
                        <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- an outside page (the code's repository), opened in a new tab -->
                        <a href={cell.href} target="_blank" rel="noopener" class="hover:underline">{cell.text}</a>
                      {:else if cell.href}
                        <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- resolvePathname calls SvelteKit resolve for this typed path -->
                        <a href={resolvePathname(cell.href)} class="hover:underline">{cell.text}</a>
                      {:else}
                        {cell.text}
                      {/if}
                    </span>
                    {#if column.footnotes && cell.sources?.length}
                      <CompareFootnotes sources={cell.sources} {...column.footnotes} />
                    {/if}
                  </span>
                </div>
              {/if}
            </td>
          {/each}
        </tr>
      {/each}
    </tbody>
  </table>
</div>
