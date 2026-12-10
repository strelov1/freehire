<script lang="ts">
  import { tick, untrack } from 'svelte';
  import { page } from '$app/state';
  import { BoardDrawer } from './boardDrawer.svelte';
  import { LoadOrder, type LoadVerdict } from './boardLoadOrder';
  import { fetchBoardRows } from './boardRows';
  import { BOARD_FILTERS, emptyColumns, listOrder, placeOnBoard, shownColumns } from './boardView';
  import { refreshAppliedCompanies } from '#lib/appliedCompanies.svelte.js';
  import { api } from '#lib/api.js';
  import { Button, EmptyState, cn } from '#lib/ui/index.js';
  import { announce } from '#lib/announce.svelte.js';
  import { ScrollEdges } from '#lib/scrollEdges.svelte.js';
  import { isAuthenticated } from '#lib/auth.svelte.js';
  import { UrlSyncedState, syncOnNavigation } from '#lib/urlSynced.svelte.js';
  import type { MyJob } from '#lib/types.js';
  import {
    BOARD_COLUMNS,
    columnOf,
    matchesQuery,
    matchesStage,
    needsAttention,
    type BoardColumnId,
    type BoardItem,
    type ClosedOutcome,
  } from '#lib/board.js';
  import { assertNever } from '#lib/utils.js';
  import { humanizeStage, stageGroupLabel } from '#lib/stages.js';
  import BoardColumn from './BoardColumn.svelte';
  import BoardList from './BoardList.svelte';
  import JobDrawer from './JobDrawer.svelte';
  import FollowUpDialog from './FollowUpDialog.svelte';
  import AddApplicationDialog from './AddApplicationDialog.svelte';
  import BoardActionError from './BoardActionError.svelte';
  import BoardEmptyState from './BoardEmptyState.svelte';
  import States from './States.svelte';
  import { messages } from './JobBoard.messages';
  import JobBoardToolbar from './JobBoardToolbar.svelte';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { format, t } from '#lib/i18n/t.js';

  // initialId (from /my/tracking/[id]) opens that application's drawer once the
  // board has loaded, so a deep link / inbox link / refresh reopens the same card.
  // It is the row id the listing served, which for a posting-backed row is that
  // posting's slug — so the inbox's existing slug links keep resolving.
  // initial carries the board rows fetched in the route's server load, so the board
  // paints with the page (no client fetch on mount); a caller that omits it falls
  // back to a client fetch. Mutations still reload() client-side.
  // `view` picks the presentation. This component owns the rows, the mutations and the
  // application panel; the board and the list are two renderings of the same thing, and
  // keeping one owner is what stops them drifting apart.
  let {
    initialId,
    initialItem,
    initialAutoApply = false,
    initial,
    view = 'board',
  }: {
    initialItem?: MyJob;
    initialAutoApply?: boolean;
    initialId?: string;
    initial?: MyJob[];
    view?: 'board' | 'list';
  } = $props();
  let openedInitial = false;

  const s = $derived(t(messages, locale()));
  // The stage groups' labels are the generated vocabulary, translated in
  // `stages.messages.ts`; the inbox is ours, and reads as the "No stage" option every
  // stage picker already offers.
  const columnLabel = (col: { id: BoardColumnId; label: string }) =>
    col.id === 'unstaged' ? s.noStage : stageGroupLabel(col.id, locale());

  // Per-column arrays are the source of truth once loaded; svelte-dnd-action
  // moves BoardItem objects between them. cardCol tracks each card's persisted
  // column so a finalize can tell which card actually moved into a zone.
  let columns = $state<Record<BoardColumnId, BoardItem[]>>(emptyColumns());
  const rowWhere = (match: (i: BoardItem) => boolean) => Object.values(columns).flat().find(match);
  let cardCol = $state<Record<string, BoardColumnId>>({});
  let status = $state<'loading' | 'ready' | 'error'>('loading');

  // The drawer (see BoardDrawer); load() reverts a Closed drop it closes on.
  const drawer = new BoardDrawer(
    () => view,
    async () => {
      await load();
    },
  );
  // The follow-up dialog is its own overlay, not a drawer tab: it is reached from
  // the card's silence badge and closes back to the board.
  let followUpItem = $state.raw<BoardItem | null>(null);
  // The add-application dialog, mounted while open (see AddApplicationDialog).
  let adding = $state(false);
  // A write that failed and was rolled back. Shown as a pinned alert rather than beside the
  // board, because the drawer covers the viewport and a stage picked there fails there too.
  let actionError = $state<string | null>(null);
  // While a card is being dragged the columns must not snap: the library auto-scrolls the
  // row toward the pointer, and a mandatory snap would keep yanking it back.
  let dragging = $state(false);
  let searchInput = $state<HTMLInputElement>();
  let emptyState = $state<HTMLDivElement>();

  // Lay the fetched rows out into the columns (see placeOnBoard) and open the deep-linked
  // drawer once.
  function build(rows: MyJob[]) {
    ({ columns, cardCol } = placeOnBoard(rows));
    status = 'ready';
    // Deep link: open the requested application's drawer once, after the board is
    // built. A slug that isn't on the board — one the user has neither saved nor
    // tracked — just leaves the board showing.
    if (initialId && !openedInitial) {
      const found = rowWhere((i) => i.id === initialId);
      if (found) openInitial(found);
    }
  }

  function openInitial(item: MyJob) {
    if (openedInitial || item.id !== initialId || columnOf(item) === null) return;
    openedInitial = true;
    drawer.openDeepLinked(item);
  }

  const order = new LoadOrder();
  let latestLoad: Promise<boolean> = Promise.resolve(true);

  // `quiet` refreshes in place: the board stays drawn (and scrolled) while it reloads, and a
  // failed refresh leaves it standing rather than replacing it with the load error.
  function load(quiet = false): Promise<boolean> {
    latestLoad = fetchBoard(quiet, order.begin());
    return latestLoad;
  }

  function reloadIfStale(quiet: boolean, verdict: () => LoadVerdict): Promise<boolean> | undefined {
    const state = verdict();
    if (state === 'fresh') return;
    if (state === 'superseded') return latestLoad;
    return order.waitForWrites().then(() => (verdict() === 'superseded' ? latestLoad : load(quiet)));
  }

  async function fetchBoard(quiet: boolean, verdict: () => LoadVerdict): Promise<boolean> {
    if (!quiet) status = 'loading';
    try {
      // Untracked, or the effect that starts the first load re-runs with the drawer.
      const target = untrack(() => drawer.item);
      const rows = await fetchBoardRows(target ?? undefined);
      const reload = reloadIfStale(quiet, verdict);
      if (reload) return reload;
      build(rows);
      if (target && drawer.item?.id === target.id) {
        const fresh = rowWhere((row) => row.id === target.id);
        if (fresh) drawer.item = fresh;
        else drawer.close();
      }
      return true;
    } catch {
      const reload = reloadIfStale(quiet, verdict);
      if (reload) return reload;
      if (!quiet) status = 'error';
      return false;
    }
  }

  // Server-preloaded rows paint immediately (SSR + client-nav both run the route's
  // server load). `initial` is fixed for this mount (drawer open/close is pushState,
  // not a reload), so capture its presence once and only bootstrap a client fetch
  // when the caller gave us none.
  const preloaded = untrack(() => !!initial);
  untrack(() => {
    if (initial) build(initial);
    else if (initialItem) {
      const col = columnOf(initialItem);
      if (col) {
        columns[col] = [{ ...initialItem }];
        cardCol[initialItem.id] = col;
        const target = columns[col][0];
        if (target) openInitial(target);
      }
    }
  });

  $effect(() => {
    if (!preloaded && isAuthenticated()) void load();
  });

  // Search, attention and stage, mirrored into the URL (see BOARD_FILTERS).
  const filters = new UrlSyncedState(new URLSearchParams(page.url.search), BOARD_FILTERS);
  syncOnNavigation(filters);
  const query = $derived(filters.value.q);
  const attentionOnly = $derived(filters.value.attention);
  // The stage filter is the list's: on the board the columns already ARE that filter,
  // so it is neither offered nor applied there — a `?stage=` carried over from the
  // list must not quietly empty five of the six columns.
  const stageFilter = $derived(view === 'list' ? filters.value.stage : '');

  const sort = $derived(filters.value.sort);
  const searching = $derived(query.trim().length > 0);
  const filtering = $derived(searching || attentionOnly || stageFilter !== '');
  const matchesFilters = (i: BoardItem) =>
    matchesQuery(i, query) && (!attentionOnly || needsAttention(i)) && matchesStage(i, stageFilter);
  const shown = $derived(shownColumns(columns, filtering ? matchesFilters : null, sort));
  const listItems = $derived(listOrder(shown, sort));
  const total = $derived(Object.values(columns).flat().length);
  const matched = $derived(Object.values(shown).flat().length);

  function clearSearch() {
    filters.setNow({ ...filters.value, q: '' });
    searchInput?.focus();
  }

  function clearFilters() {
    filters.setNow({ ...filters.value, q: '', attention: false, stage: '' });
    searchInput?.focus();
  }

  function onconsider(id: BoardColumnId, items: BoardItem[]) {
    dragging = true;
    columns[id] = items; // live preview during the drag
  }

  function onfinalize(id: BoardColumnId, items: BoardItem[]) {
    dragging = false;
    columns[id] = items;
    for (const item of items) {
      if (cardCol[item.id] !== id) {
        cardCol[item.id] = id;
        void persistMove(item, id);
      }
    }
  }

  // The application's own name, the way the card shows it — the posting can be gone.
  const jobName = (item: MyJob) => item.job?.title || item.role_title || s.untitledJob;

  const columnName = (id: BoardColumnId) => {
    const col = BOARD_COLUMNS.find((c) => c.id === id);
    return col ? columnLabel(col) : id;
  };

  const stageName = (stage: string | null) => (stage ? humanizeStage(stage, locale()) : s.noStage);

  // Polite confirmation of a stage change, for whoever cannot see the card move.
  function announceMove(item: MyJob, where: string) {
    actionError = null;
    announce(format(s.movedTo, { job: jobName(item), stage: where }));
  }

  // The visible alert is mounted together with its text, which a screen reader usually
  // does not read; the shared announcer's standing region carries the voice.
  function showError(message: string) {
    actionError = message;
    announce(message, 'assertive');
  }

  // A rejected move: reload to resync (the simplest correct revert for a small board), then
  // say so — naming where the card actually landed, which only the reload knows.
  async function rollBack(item: MyJob) {
    await load();
    const col = cardCol[item.id];
    showError(
      col
        ? format(s.moveFailed, { job: jobName(item), stage: columnName(col) })
        : format(s.moveFailedNoStage, { job: jobName(item) }),
    );
    // The drawer still holds the object the reload replaced; point it at the fresh one so it
    // shows the stage the server kept rather than the one that failed.
    if (drawer.item?.id === item.id) {
      const fresh = rowWhere((i) => i.id === item.id);
      if (fresh) drawer.item = fresh;
    }
  }

  // Map a drop target to the backend write. Optimistic: on failure roll back and say so.
  async function persistMove(item: BoardItem, to: BoardColumnId) {
    const done = order.beginWrite();
    try {
      switch (to) {
        case 'unstaged':
          await clearStage(item);
          // A row with no saved mark has nothing to keep it on the board once its stage
          // is gone; reload rather than leave a card the next load would not show.
          if (!item.saved_at) {
            done();
            await load();
          }
          break;
        case 'preparing':
        case 'applied':
        case 'interview':
        case 'offer':
          item.stage = to;
          await api.trackApplication(item.id, { stage: to });
          break;
        case 'closed':
          // Outcome unknown until the user picks: open the drawer, require a choice.
          drawer.askOutcome(item);
          return;
        default:
          assertNever(to);
      }
      announceMove(item, columnName(to));
    } catch {
      done();
      await rollBack(item);
    } finally {
      done();
    }
  }

  async function chooseOutcome(outcome: ClosedOutcome) {
    if (!drawer.item) return;
    const item = drawer.item;
    item.stage = outcome;
    drawer.pendingOutcome = false;
    const done = order.beginWrite();
    try {
      await api.trackApplication(item.id, { stage: outcome });
      announceMove(item, stageName(outcome));
    } catch {
      done();
      await rollBack(item);
    } finally {
      done();
    }
  }

  // The drawer acts on whatever is open; a list row acts on itself. Same write either
  // way, so the panel just names the open application.
  async function setStage(stage: string) {
    if (drawer.item) await applyStage(drawer.item, stage);
  }

  // The drawer makes the actual review call itself (it alone holds the queue id, loaded
  // via getTrackedApplication) and calls this only to report the outcome — the mutation on
  // drawer.item belongs here, the same division applyStage/setStage already draw for stage.
  function applyAutoApplyReview(decision: 'approved' | 'declined') {
    if (drawer.item) {
      const done = order.beginWrite();
      drawer.item.auto_apply_status = decision;
      done();
    }
  }

  async function applyStage(item: BoardItem, stage: string) {
    const done = order.beginWrite();
    const prevCol = cardCol[item.id];
    item.stage = stage || null;
    // "No stage" clears the pipeline, not the job. A SAVED job then falls back to the
    // no-stage inbox (columnOf), where the board keeps a job you have taken on but not
    // started — so this reads as moving the card back to the start rather than as
    // deleting it. Only a job that was never saved leaves the board.
    if (!stage) item.applied_at = null;
    const nextCol = columnOf(item);
    if (nextCol === null) {
      // Never saved, and now untracked: drop the card and close the drawer. Nothing is
      // lost — the posting is still in the catalogue, it is just not on this board.
      if (prevCol) {
        columns[prevCol] = columns[prevCol].filter((i) => i.id !== item.id);
        Reflect.deleteProperty(cardCol, item.id);
      }
      drawer.close();
    } else if (prevCol && nextCol !== prevCol) {
      columns[prevCol] = columns[prevCol].filter((i) => i.id !== item.id);
      columns[nextCol] = [item, ...columns[nextCol]];
      cardCol[item.id] = nextCol;
    }
    try {
      // Empty stage is not a vocabulary value — clearing progress keeps the saved
      // mark but removes the application, so the job leaves the board.
      if (stage) {
        await api.trackApplication(item.id, { stage });
      } else {
        await clearStage(item);
      }
      announceMove(item, stageName(stage || null));
    } catch {
      done();
      await rollBack(item);
    } finally {
      done();
    }
  }

  // The write behind "No stage", whether picked from a selector or by dropping a card
  // into the inbox column.
  async function clearStage(item: BoardItem) {
    item.stage = null;
    item.applied_at = null;
    // Keeping the bookmark only means something while there is a posting to bookmark.
    // An application whose posting was removed has no saved mark to preserve, and
    // saveJob is addressed by a slug it does not have.
    if (item.job) {
      await api.saveJob(item.job.public_slug);
      item.saved_at ??= new Date().toISOString();
    }
    await api.clearApplicationStage(item.id);
    void refreshAppliedCompanies();
  }

  // Rejects on failure: the editor reports it beside itself and keeps the text for a retry.
  // The row is written only once the server has it — writing it first would push the old
  // value back into the editor on a rollback and lose what the user typed.
  //
  // Bound to the item rather than read from drawer.item: the editor also saves on teardown,
  // which on a close runs after drawer.item is already null.
  async function saveNotes(item: BoardItem, notes: string) {
    const done = order.beginWrite();
    try {
      await api.trackApplication(item.id, { notes });
      item.notes = notes;
    } catch (e) {
      // Saved on the way out (Escape, Back): the editor is gone, so the board says it.
      if (drawer.item?.id !== item.id) showError(format(s.notesFailed, { job: jobName(item) }));
      throw e;
    } finally {
      done();
    }
  }

  // Shared by the card and drawer. Untracking clears progress and notes, so the
  // card leaves only after the server agrees. Each caller displays a failure in place.
  async function removeItem(item: MyJob) {
    const done = order.beginWrite();
    try {
      await api.untrackApplication(item.id);
      void refreshAppliedCompanies();
    } catch {
      throw new Error(s.removeFailed);
    } finally {
      done();
    }
    const col = cardCol[item.id];
    if (col) {
      columns[col] = columns[col].filter((i) => i.id !== item.id);
      Reflect.deleteProperty(cardCol, item.id);
    }
    if (drawer.item?.id === item.id) drawer.close();
    announce(format(s.removed, { job: jobName(item) }));
    // The card that opened the drawer is gone, so the drawer's own focus return would land
    // on <body>. The search field is the board's first control and is there in both views.
    // The last card going takes the field with it; the empty state stands in.
    await tick();
    (searchInput ?? emptyState)?.focus();
  }

  async function remove() {
    if (drawer.item) await removeItem(drawer.item);
  }

  let removing = $state<string[]>([]);
  async function quickRemove(item: MyJob) {
    if (removing.includes(item.id)) return;
    removing = [...removing, item.id];
    actionError = null;
    try {
      await removeItem(item);
    } catch {
      showError(s.removeFailed);
    } finally {
      removing = removing.filter((id) => id !== item.id);
    }
  }

  // The row of columns is wider than a phone, and a hidden scrollbar leaves nothing saying
  // so: fade whichever edge still has columns beyond it.
  const rowEdges = new ScrollEdges();
  let boardRow = $state<HTMLDivElement>();
  let visibleColumn = $state<BoardColumnId>('unstaged');

  $effect(() => {
    if (boardRow)
      untrack(() => {
        const first =
          (initialId ? cardCol[initialId] : undefined) ??
          BOARD_COLUMNS.find((column) => shown[column.id].length > 0)?.id;
        if (first) goToColumn(first);
        else syncVisibleColumn();
      });
  });

  function syncVisibleColumn() {
    if (!boardRow) return;
    const left = boardRow.getBoundingClientRect().left;
    let nearest = Infinity;
    for (const [index, column] of BOARD_COLUMNS.entries()) {
      const section = boardRow.children[index];
      if (!section) continue;
      const rect = section.getBoundingClientRect();
      const distance = Math.abs(rect.left - left);
      if (distance < nearest) {
        nearest = distance;
        visibleColumn = column.id;
      }
    }
  }

  function goToColumn(id: string) {
    const index = BOARD_COLUMNS.findIndex((col) => col.id === id);
    const section = boardRow?.children[index];
    if (!boardRow || !section) return;
    boardRow.scrollLeft += section.getBoundingClientRect().left - boardRow.getBoundingClientRect().left;
    syncVisibleColumn();
  }

  // Back and Forward over the drawer's history entry (see BoardDrawer.follow).
  $effect(() => {
    const id = page.state.trackingItem;
    untrack(() => drawer.follow(id, (want) => rowWhere((i) => i.id === want)));
  });

  // A card added from outside freehire: reload rather than splice it in (its id, stage group
  // and company are the server's to shape), then name it as the board now shows it.
  async function onAdded(slug: string) {
    const refreshed = await load(true);
    void refreshAppliedCompanies();
    const card = rowWhere((i) => i.job?.public_slug === slug);
    if (refreshed && card) {
      // A filter that hides the new card would leave the success message unbacked.
      if (filtering && !matchesFilters(card)) clearFilters();
      actionError = null;
      announce(format(s.added, { job: jobName(card) }));
    } else showError(s.addedNotShown);
    // The first card replaces the empty state and its button, so focus the search field.
    await tick();
    (searchInput ?? emptyState)?.focus();
  }

  function openFollowUp(item: MyJob) {
    followUpItem = item as BoardItem;
  }

  // Stamp the recorded chase onto the card in place. The board holds the only copy
  // of the row, and reloading the whole listing to learn one timestamp is noise —
  // the same optimistic treatment stage moves already get.
  function markChased(at: string) {
    if (followUpItem) followUpItem.followed_up_at = at;
  }
</script>

{#if status === 'loading'}
  <States state="loading" />
{:else if status === 'error'}
  <States state="error" message={s.loadError} />
{:else if total === 0}
  <BoardEmptyState bind:element={emptyState} onadd={() => (adding = true)} />
{:else}
  <JobBoardToolbar
    bind:searchInput
    {filters}
    {searching}
    onClearSearch={clearSearch}
    {view}
    {visibleColumn}
    onGoToColumn={goToColumn}
    {columnLabel}
    counts={Object.fromEntries(BOARD_COLUMNS.map((c) => [c.id, shown[c.id].length]))}
    {filtering}
    {matched}
    {total}
    onAdd={() => (adding = true)}
  />

  {#if filtering && matched === 0}
    <div class="rounded-xl border border-dashed border-border">
      <EmptyState title={s.noMatches} description={s.noMatchesDescription}>
        {#snippet action()}
          <Button variant="outline" size="sm" class="min-h-11 sm:min-h-0" onclick={clearFilters}
            >{s.clearFilters}</Button
          >
        {/snippet}
      </EmptyState>
    </div>
  {:else if view === 'list'}
    <!-- Keyed on the filters so a new search starts from the first page: the list draws
         rows a page at a time, and a cleared filter would otherwise redraw every row a
         long scroll had reached, in one update. -->
    {#key `${query}|${attentionOnly}|${stageFilter}|${sort}`}
      <BoardList
        items={listItems}
        onopen={(item) => drawer.open(item)}
        onsetstage={applyStage}
        onremove={quickRemove}
        {removing}
      />
    {/key}
  {:else}
    <div
      bind:this={boardRow}
      onscroll={syncVisibleColumn}
      {@attach rowEdges.attach}
      class={cn(
        'no-scrollbar flex gap-3 overflow-x-auto pb-2',
        !dragging && 'snap-x snap-mandatory',
        !rowEdges.atStart && 'mask-l-from-97%',
        !rowEdges.atEnd && 'mask-r-from-97%',
      )}
    >
      {#each BOARD_COLUMNS as col (col.id)}
        <BoardColumn
          id={col.id}
          label={columnLabel(col)}
          emptyHint={s.columnEmpty}
          items={shown[col.id]}
          dragDisabled={filtering || sort !== 'default'}
          {onconsider}
          {onfinalize}
          onopen={(item) => drawer.open(item)}
          onremove={quickRemove}
          {removing}
        />
      {/each}
    </div>
  {/if}
{/if}

{#if actionError}
  <BoardActionError message={actionError} ondismiss={() => (actionError = null)} />
{/if}

{#if drawer.item}
  {#key drawer.item.id}
    {@const item = drawer.item}
    <JobDrawer
      initialTab={drawer.onDeepLink && initialAutoApply ? 'auto_apply' : 'application'}
      {item}
      pendingOutcome={drawer.pendingOutcome}
      onsetstage={setStage}
      onsavenotes={(notes) => saveNotes(item, notes)}
      onchooseoutcome={chooseOutcome}
      onautoapplyreview={applyAutoApplyReview}
      onremove={remove}
      onclose={drawer.close}
      onfollowup={openFollowUp}
      blocked={!!followUpItem}
    />
  {/key}
{/if}

{#if adding}
  <AddApplicationDialog onclose={() => (adding = false)} onadded={onAdded} />
{/if}

{#if followUpItem}
  {#key followUpItem.id}
    <FollowUpDialog
      slug={followUpItem.job?.public_slug ?? ''}
      company={followUpItem.job?.company ?? followUpItem.company_slug}
      onclose={() => (followUpItem = null)}
      onrecorded={markChased}
    />
  {/key}
{/if}
