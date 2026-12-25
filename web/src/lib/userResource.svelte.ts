// Shared base for the per-user "load once, reset on sign-out" module-singleton
// stores (savedSearches, profile, notifications, viewedJobs). Each is a module-level
// singleton that survives the soft invalidateAll() on logout, so it MUST be dropped
// when the session ends — otherwise the next user signing in on the same tab sees the
// previous user's data. This base owns the load-once + generation-guard + reset
// scaffolding so every store shares one correct implementation, and auto-registers
// each instance so the sign-out sweep can't forget a new store (the cause of a past
// viewed-jobs leak: the reset list lived apart from the store definitions).

import { browser } from '$app/env';
import { SvelteSet } from 'svelte/reactivity';

// Every UserResource registers here on construction; resetUserStores() (called from
// the root layout on sign-out) drops them all, so a new per-user store participates
// automatically — there is no hand-maintained list to forget.
const registry: UserResource<unknown>[] = [];

/** Drop every per-user store's cached data. Called on sign-out; idempotent. */
export function resetUserStores(): void {
  for (const store of registry) store.reset();
}

export abstract class UserResource<T> {
  // Reactive so readers can distinguish "not loaded yet" from "loaded, empty" (both
  // may leave the resource blank) — e.g. the filter modal hides its profile action
  // until the load settles instead of flashing the wrong affordance.
  #loaded = $state(false);
  // The in-flight load, shared so concurrent callers issue one request.
  #loading: Promise<void> | null = null;
  // Bumped by reset(); a load resolving after a reset (a same-tab user handoff) is
  // discarded instead of repopulating with the previous user's data.
  #generation = 0;
  // Numbers each reload(), so an older read that lands after a newer one is dropped.
  #latestRead = 0;

  constructor() {
    registry.push(this as UserResource<unknown>);
  }

  /** True once the resource has been loaded (or populated by a mutation). */
  get loaded(): boolean {
    return this.#loaded;
  }

  /** Which signed-in session this store holds; reset() moves it on. For a store that also
   *  accepts reads made outside it, so it can drop one that outlived a sign-out. */
  protected get generation(): number {
    return this.#generation;
  }

  /** Fetch this resource's data (one or more API calls). */
  protected abstract load(): Promise<T>;
  /** Copy fetched data into reactive state. */
  protected abstract apply(data: T): void;
  /** Clear reactive state back to its signed-out default. */
  protected abstract clearState(): void;

  /** Mark the resource loaded after a mutation populated it fresh (so a later
   *  ensureLoaded() is a no-op instead of a redundant fetch), and drop any reload still in
   *  flight: it was asked before the mutation landed, so its answer is the older one. */
  protected markLoaded(): void {
    this.#loaded = true;
    this.#latestRead++;
  }

  /** Load once. Repeat calls reuse the first load (or its in-flight promise). No-op
   *  on the server; a failed load leaves the resource in its empty/default state. */
  async ensureLoaded(): Promise<void> {
    if (!browser || this.#loaded) return;
    if (this.#loading) return this.#loading;
    const gen = this.#generation;
    this.#loading = this.load()
      .then((data) => {
        if (gen !== this.#generation) return; // reset() ran mid-load — discard stale data.
        if (this.#loaded) return; // a refresh or a write landed first and is newer.
        this.apply(data);
        this.#loaded = true;
      })
      .catch((err: unknown) => {
        // best-effort: a failed load just leaves the empty/default state.
        console.warn('user store: load failed', err);
      })
      .finally(() => {
        if (gen === this.#generation) this.#loading = null;
      });
    return this.#loading;
  }

  /** Re-fetch now, whatever `ensureLoaded` already did. Rejects on a failure, for a
   *  caller with its own error state. Generation-guarded like the first load: a read
   *  still in flight when the user signs out must not repopulate the store with their
   *  data for whoever signs in next on the same tab. Resolves whether THIS read's answer
   *  was applied — false when a reset or a newer read superseded it. */
  protected async reload(): Promise<boolean> {
    const gen = this.#generation;
    const read = ++this.#latestRead;
    const data = await this.load();
    // A newer read started meanwhile: its answer is the current one, whichever lands first.
    if (gen !== this.#generation || read !== this.#latestRead) return false;
    this.apply(data);
    this.#loaded = true;
    return true;
  }

  /** Re-fetch after a write, which `ensureLoaded` would no-op once loaded. Best-effort:
   *  a failure keeps the previous copy rather than blanking it. */
  async refresh(): Promise<void> {
    try {
      await this.reload();
    } catch (err) {
      console.warn('user store: refresh failed', err);
    }
  }

  /** Drop cached data + the loaded flag on sign-out, so the next user loads their own. */
  reset(): void {
    this.#generation++;
    this.clearState();
    this.#loaded = false;
    this.#loading = null;
  }
}

/** The writes about one slug that are still on their way. */
interface PendingWrites {
  /** Settles with the last of them, and never rejects. */
  last: Promise<void>;
  /** The mark as the server has it. */
  confirmed: boolean;
}

/**
 * SlugSet is a UserResource whose payload is a set of job slugs — "which jobs has this user
 * saved / viewed / dismissed". All three answered that question with the same thirty lines:
 * a SvelteSet in $state, `has`, `mark`, sometimes `unmark`, and the two hooks that swap the
 * set on load and drop it on reset. Only the endpoint differed.
 *
 * A subclass supplies `list()` and nothing else. `unmark` is here rather than in the two
 * subclasses that had it because the third simply never needed it — an absent caller is not a
 * different rule.
 *
 * SvelteSet, not a plain Set: a plain Set in $state is not deeply reactive, so an in-place
 * `.add`/`.delete` would not re-run readers. SvelteSet makes both the mutation and the load
 * reassignment trigger dependent $derived/$effect.
 */
export abstract class SlugSet extends UserResource<string[]> {
  #slugs = $state(new SvelteSet<string>());
  // Every slug whose mark was set here, in order, and the writes still on their way. A read is
  // as old as its question, so it gives way to both.
  #changed: string[] = [];
  // eslint-disable-next-line svelte/prefer-svelte-reactivity -- bookkeeping, never read in a reactive context
  #pending = new Map<string, PendingWrites>();

  /** Fetch the user's slugs. */
  protected abstract list(): Promise<string[]>;

  protected async load(): Promise<string[]> {
    const asked = this.#changed.length;
    const slugs = await this.list();
    const newer = [...this.#changed.slice(asked), ...this.#pending.keys()];
    return [...slugs.filter((slug) => !newer.includes(slug)), ...newer.filter((slug) => this.has(slug))];
  }

  has(slug: string): boolean {
    return this.#slugs.has(slug);
  }

  /** Record a slug locally, so the card reacts immediately without re-fetching the set. */
  mark(slug: string) {
    this.#set(slug, true);
  }

  /** Drop a slug's mark locally, after the write that undid it succeeded. */
  unmark(slug: string) {
    this.#set(slug, false);
  }

  #set(slug: string, marked: boolean) {
    this.#changed.push(slug);
    if (marked) this.#slugs.add(slug);
    else this.#slugs.delete(slug);
  }

  /** Take one slug's mark from a read of it. */
  async read(slug: string, answer: Promise<boolean>): Promise<void> {
    const session = this.generation;
    const asked = this.#changed.length;
    const marked = await answer;
    if (session !== this.generation || this.#pending.has(slug) || this.#changed.includes(slug, asked)) return;
    this.#set(slug, marked);
  }

  /**
   * Set one slug's mark here at once and tell the server. Writes about one slug wait for each
   * other, so the server takes them in the order the user made them. After the last one the mark
   * is what the server has, so a refused write is taken back; the promise rejects with it.
   */
  async write(slug: string, marked: boolean, send: () => Promise<unknown>): Promise<void> {
    const session = this.generation;
    const pending = this.#pending.get(slug) ?? { last: Promise.resolve(), confirmed: this.has(slug) };
    this.#pending.set(slug, pending);
    this.#set(slug, marked);

    const sent = pending.last.then(async () => {
      if (session !== this.generation) return; // not with the next account's session
      await send();
      pending.confirmed = marked;
    });
    const settled = sent.catch(() => {});
    pending.last = settled;
    await settled;
    if (session === this.generation && pending.last === settled) {
      this.#pending.delete(slug);
      this.#set(slug, pending.confirmed);
    }
    return sent;
  }

  protected apply(slugs: string[]) {
    this.#slugs = new SvelteSet(slugs);
  }

  protected clearState() {
    this.#changed = [];
    this.#pending.clear();
    this.#slugs = new SvelteSet();
  }
}
