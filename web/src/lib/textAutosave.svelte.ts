// Autosave for a card of typed fields: save a second after typing stops, or at once when
// focus leaves the card, with an Undo back to what was saved before. One copy of the
// rules every such card needs, because each is easy to get subtly wrong (#3879):
//
// - Edits that are not saved make the card's boxes newer than anything stored, so while there
//   are any (or a save is out) the saved value must not be copied back over them: `follow`
//   waits. That is also what keeps an invalid value, or one whose save failed, on screen to
//   be fixed or retried rather than replaced.
// - The boxes may be older than what is stored, since other tabs write it too. So a save is
//   not what they hold but what was changed in them, made to the value stored by then.
// - A save that failed may have been stored all the same, with only its answer lost. So the
//   next one makes the same change again before its own, and goes out even when the boxes are
//   back to what they showed.
// - A value that fails `valid` is not saved, and stays unsent.
// - Boxes with nothing changed in them save nothing, so leaving an untouched field is free.

import { untrack } from 'svelte';
import { withEdit } from '#lib/ownEdit.js';
import type { SaveStatus } from '#lib/saveStatus.svelte.js';
import { same } from '#lib/values.js';

const SAVE_AFTER_MS = 1000;

type Options<T> = {
  status: SaveStatus;
  /** The card's current boxes, normalised the way they would be saved. */
  read: () => T;
  /** Read what is stored now and write what `edit` makes of it. Called with nothing, `edit`
   *  starts from what the boxes were filled with. Undo comes through here too. */
  save: (edit: (stored?: T) => T) => Promise<unknown>;
  /** Whether a value may be saved at all. */
  valid?: (value: T) => boolean;
  /** Told when `valid` refuses a value, on the timed save as well as on leaving the card,
   *  so a card that can mark the field at once does. */
  refused?: (value: T) => void;
  /** What may be saved when an edit that failed is sent again, by Retry, the next save or on
   *  leaving the card: somebody may have changed the same field since. Given what is stored, what
   *  the edit was made on and what it makes of the stored value. */
  resent?: (stored: T, from: T, made: T) => T;
};

export class TextAutosave<T> {
  #opts: Options<T>;
  // Whether the boxes hold an edit that has not been saved.
  #dirty = $state(false);
  #timer: ReturnType<typeof setTimeout> | undefined;
  // What the boxes held when they last agreed with what is stored. The next edit is counted
  // from here, so it only moves once a save has landed or the boxes follow the saved value.
  #agreed: T;
  // What they held at each save that failed since.
  #unsure: T[] = [];
  // The value of the save still on its way, if one is. It, not `#agreed`, is what the boxes
  // differ from meanwhile: a box reverted mid-save must still be sent, and a box unchanged
  // since need not.
  #sending: { value: T } | undefined;
  // Counts the writes this card has started. Only the newest may clear `#dirty`: an older
  // write landing late would otherwise release a card whose boxes it no longer describes.
  #generation = 0;

  /** Create it once the boxes hold the saved value. */
  constructor(opts: Options<T>) {
    this.#opts = opts;
    this.#agreed = opts.read();
  }

  /** True while the boxes hold something newer than what is saved. */
  get holding(): boolean {
    return this.#dirty || this.#opts.status.saving;
  }

  /** Run `copy`, which brings the boxes up to the saved value, unless they hold something
   *  newer. Call it from an effect that reads the saved value; it runs again once a save has
   *  landed. The boxes are read untracked on purpose: a keystroke must never re-run the effect,
   *  because the browser runs it between the value update and the `oninput` that marks the
   *  edit, when the box would still look unedited. */
  follow(copy: () => void): void {
    if (this.holding) return;
    untrack(() => {
      copy();
      this.#agreed = this.#opts.read();
    });
  }

  /** Call on every edit. */
  edited(): void {
    this.#dirty = true;
    clearTimeout(this.#timer);
    this.#timer = setTimeout(() => this.commit(), SAVE_AFTER_MS);
  }

  /** Save now, if there is anything to save. Returns false when `valid` refused the
   *  value. `quiet` is for the card going away (see SaveStatus.run). */
  commit(quiet = false): boolean {
    clearTimeout(this.#timer);
    this.#timer = undefined;
    if (!this.#dirty) return true;
    const { status, read, save, valid, refused, resent } = this.#opts;
    const next = read();
    if (valid && !valid(next)) {
      refused?.(next);
      return false;
    }
    const unchanged = this.#sending
      ? same(next, this.#sending.value)
      : this.#unsure.length === 0 && same(next, this.#agreed);
    if (unchanged) {
      // On its way already, and saved only once it lands; or never changed at all.
      this.#dirty = this.#sending !== undefined;
      return true;
    }
    let from = this.#agreed;
    // The write clears `#dirty` itself: SaveStatus.retry() re-runs THIS write without passing
    // through commit(), so only the write can tell the card a retry landed. Typing that arrived
    // meanwhile is still unsent, so it is cleared only when there was none, and only by the
    // newest write: A, then B, then a box edited back to A must not be released by A landing
    // while B is still out.
    const generation = ++this.#generation;
    const write = () =>
      save((stored = this.#agreed) => {
        // Read as the save is sent: the one before it may have landed since.
        from = this.#agreed;
        let at = from;
        let made = stored;
        for (const to of this.#unsure) {
          made = withEdit(made, at, to);
          at = to;
        }
        if (resent) made = resent(stored, from, made);
        return withEdit(made, at, next);
        // Not `await`, which the dev build stretches past the start of the next save.
      }).then(
        () => {
          this.#agreed = next;
          this.#unsure = [];
          if (generation === this.#generation && same(read(), next)) this.#dirty = false;
        },
        (e: unknown) => {
          this.#unsure.push(next);
          throw e;
        },
      );
    const sending = { value: next };
    this.#sending = sending;
    const undo = () => save((stored = next) => withEdit(stored, next, from));
    void status.run(write, { undo }, quiet).then(() => {
      if (this.#sending === sending) this.#sending = undefined;
    });
    return true;
  }
}
