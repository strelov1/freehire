import { describe, expect, it, vi } from 'vitest';
import { SaveStatus } from './saveStatus.svelte';
import { TextAutosave } from './textAutosave.svelte';

vi.mock('$app/state', () => ({ page: { data: { locale: 'en' }, url: new URL('http://localhost/') } }));

type Contacts = { name: string; phone: string; links: string[] };

/** A card's boxes over a stored value that others write too. Each save waits for its turn and
 *  then for `reach`, the request, which may fail. */
function card(reach: () => Promise<unknown> = () => Promise.resolve()) {
  const seed: Contacts = { name: 'Ada', phone: '', links: [] };
  const boxes = { ...seed };
  const server = { value: seed };
  const status = new SaveStatus();
  let queue: Promise<unknown> = Promise.resolve();
  const autosave = new TextAutosave<Contacts>({
    status,
    read: () => ({ ...boxes }),
    save: (edit) => {
      const sent = queue.then(async () => {
        const next = edit(server.value);
        await reach();
        server.value = next;
      });
      queue = sent.catch(() => {});
      return sent;
    },
  });
  return {
    status,
    autosave,
    boxes,
    server,
    type: (value: Partial<Contacts>) => {
      Object.assign(boxes, value);
      autosave.edited();
    },
    /** What a card does when its saved value changes or a save has landed. */
    follow: () => autosave.follow(() => Object.assign(boxes, server.value)),
  };
}

/** Requests the test answers one by one. */
function requests() {
  const waiting: { resolve: () => void; reject: (e: Error) => void }[] = [];
  const reach = vi.fn(() => new Promise<void>((resolve, reject) => waiting.push({ resolve, reject })));
  const nth = (n: number) =>
    vi.waitFor(() => {
      const request = waiting[n];
      if (!request) throw new Error(`request ${n} was not sent`);
      return request;
    });
  return {
    reach,
    land: async (n: number) => (await nth(n)).resolve(),
    fail: async (n: number) => (await nth(n)).reject(new Error('offline')),
  };
}

const settle = () => new Promise((resolve) => setTimeout(resolve, 0));

describe('what a save changes', () => {
  it('leaves alone what the boxes show as it was, though it is saved differently by now', async () => {
    const { autosave, server, status, type } = card();
    server.value = { name: 'Ada', phone: '+351 900', links: ['a.com'] };

    type({ name: 'Ada Lovelace', links: ['b.com'] });
    autosave.commit();

    await vi.waitFor(() => expect(status.state).toBe('saved'));
    expect(server.value).toEqual({ name: 'Ada Lovelace', phone: '+351 900', links: ['a.com', 'b.com'] });
  });

  it('takes an edit back on Undo, and nothing saved since by others', async () => {
    const { autosave, server, status, type } = card();
    type({ name: 'Ada Lovelace' });
    autosave.commit();
    await vi.waitFor(() => expect(status.canUndo).toBe(true));

    server.value = { ...server.value, phone: '+351 900' };
    await status.undo();
    expect(server.value).toEqual({ name: 'Ada', phone: '+351 900', links: [] });
  });

  // The store still holds the value from before the first save while that save is in flight.
  // Compared with it, a box reverted in the meantime looks unchanged.
  it('sends a revert made while the first save is still in flight', async () => {
    const { reach, land } = requests();
    const { autosave, server, type } = card(reach);

    type({ links: ['a.com'] });
    autosave.commit();
    type({ links: [] });
    autosave.commit();
    await land(0);
    await land(1);
    await settle();

    expect(server.value.links).toEqual([]);
    expect(autosave.holding).toBe(false);
  });

  it('sends an edit whose own save failed with the next one', async () => {
    const { reach, land, fail } = requests();
    const { autosave, server, type } = card(reach);

    type({ name: 'Ada Lovelace' });
    autosave.commit();
    await fail(0);
    await settle();
    type({ phone: '+351 900' });
    autosave.commit();
    await land(1);
    await settle();

    expect(server.value).toEqual({ name: 'Ada Lovelace', phone: '+351 900', links: [] });
  });

  // The request was stored, and only its answer was lost.
  it('drops what a failed save may have stored once the box holds something else', async () => {
    const { reach, land, fail } = requests();
    const { autosave, server, type } = card(reach);

    type({ name: 'Ada L', links: ['a.co'] });
    autosave.commit();
    await fail(0);
    await settle();
    server.value = { ...server.value, name: 'Ada L', links: ['a.co'] };
    type({ name: 'Ada', links: ['a.com'] });
    autosave.commit();
    await land(1);
    await settle();

    expect(server.value).toEqual({ name: 'Ada', phone: '', links: ['a.com'] });
    expect(autosave.holding).toBe(false);
  });

  it('saves the old value typed back while a Retry of the new one is out', async () => {
    const { reach, land, fail } = requests();
    const { autosave, server, status, type } = card(reach);
    type({ name: 'Bob' });
    autosave.commit();
    await fail(0);
    await vi.waitFor(() => expect(status.state).toBe('error'));

    void status.retry();
    type({ name: 'Ada' });
    autosave.commit();
    await land(1);
    await land(2);
    await settle();

    expect(server.value.name).toBe('Ada');
    expect(autosave.holding).toBe(false);
  });

  it('starts from what the boxes were filled with when the card has nothing stored', async () => {
    const written: string[][] = [];
    const boxes = { list: ['English', 'Urdu'] };
    const status = new SaveStatus();
    const autosave = new TextAutosave<string[]>({
      status,
      read: () => boxes.list,
      save: async (edit) => void written.push(edit()),
    });

    boxes.list = ['English', 'Urdu', 'Portuguese'];
    autosave.edited();
    autosave.commit();
    await vi.waitFor(() => expect(status.canUndo).toBe(true));
    await status.undo();

    expect(written).toEqual([
      ['English', 'Urdu', 'Portuguese'],
      ['English', 'Urdu'],
    ]);
  });

  it('does not resend the value already on its way', async () => {
    const { reach, land } = requests();
    const { autosave, type } = card(reach);

    type({ name: 'Ada Lovelace' });
    autosave.commit();
    type({ name: 'Ada Lovelace' });
    autosave.commit();
    await land(0);
    await settle();

    expect(reach).toHaveBeenCalledTimes(1);
    expect(autosave.holding).toBe(false);
  });

  it('saves nothing for boxes typed back to what they showed', () => {
    const { reach } = requests();
    const { autosave, type } = card(reach);
    type({ name: 'Ada L' });
    type({ name: 'Ada' });
    autosave.commit();
    expect(reach).not.toHaveBeenCalled();
    expect(autosave.holding).toBe(false);
  });
});

// While a card holds, its boxes are not brought up to the saved value; once it stops, they follow
// an Undo and what others saved.
describe('holding', () => {
  it('keeps what was typed when its save fails, until a Retry lands', async () => {
    const { reach, land, fail } = requests();
    const { autosave, boxes, follow, server, status, type } = card(reach);
    server.value = { ...server.value, phone: '+351 900' };

    type({ name: 'Ada Lovelace' });
    autosave.commit();
    await fail(0);
    await vi.waitFor(() => expect(status.state).toBe('error'));
    follow();
    expect(boxes.name).toBe('Ada Lovelace');

    // SaveStatus.retry() re-runs the write without passing through commit().
    const retried = status.retry();
    await land(1);
    expect(await retried).toBe(true);
    follow();
    expect(boxes).toEqual({ name: 'Ada Lovelace', phone: '+351 900', links: [] });
  });

  it('keeps holding typing that landed while the retry was out', async () => {
    const { reach, land, fail } = requests();
    const { autosave, status, type } = card(reach);
    type({ name: 'Ada L' });
    autosave.commit();
    await fail(0);
    await vi.waitFor(() => expect(status.state).toBe('error'));

    const retried = status.retry();
    type({ name: 'Ada Lovelace' });
    await land(1);
    await retried;
    expect(autosave.holding).toBe(true);
  });

  // A, then B while A is still out, then the box edited back to A. A landing late must
  // not release the card: the box holds an edit B is about to overwrite in the store.
  it('keeps holding when a superseded write lands after the box moved on', async () => {
    const { reach, land } = requests();
    const { autosave, type } = card(reach);

    type({ name: 'A' });
    autosave.commit();
    type({ name: 'B' });
    autosave.commit();
    type({ name: 'A' });
    await land(0);
    await land(1);
    await settle();
    expect(autosave.holding).toBe(true);
  });

  it('counts the next edit from the value the boxes followed', async () => {
    const { autosave, follow, server, status, type } = card();
    server.value = { name: 'Ada Lovelace', phone: '+351 900', links: [] };
    follow();
    type({ phone: '' });
    autosave.commit();
    await vi.waitFor(() => expect(status.state).toBe('saved'));
    expect(server.value).toEqual({ name: 'Ada Lovelace', phone: '', links: [] });
  });
});
