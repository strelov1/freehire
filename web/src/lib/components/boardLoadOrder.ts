// Orders the board's reloads against each other and against writes, so a slow response cannot
// put older rows over newer state.
//
// Two overtakings make a response stale. A newer load started after it: that one is the
// freshest word, so the older waits for it. A move or stage write began or ended since it was
// requested: its rows predate that write and would revert it on screen, though the write's own
// request succeeded, so they are dropped.
export type LoadVerdict = 'fresh' | 'superseded' | 'overtaken';

export class LoadOrder {
  #loads = 0;
  #writes = 0;
  #pending = 0;

  // Call when a reload is requested; the returned function judges its response on arrival.
  begin(): () => LoadVerdict {
    const load = ++this.#loads;
    const writes = this.#writes;
    return () => {
      if (load !== this.#loads) return 'superseded';
      if (writes !== this.#writes || this.#pending > 0) return 'overtaken';
      return 'fresh';
    };
  }

  // Call when a write starts; the returned function ends it. Idempotent, so a write can end
  // itself before the reload it triggers (which a write still pending would make overtaken)
  // and again in its finally.
  beginWrite(): () => void {
    this.#writes++;
    this.#pending++;
    let ended = false;
    return () => {
      if (ended) return;
      ended = true;
      this.#writes++;
      this.#pending--;
    };
  }
}
