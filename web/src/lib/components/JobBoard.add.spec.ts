// JobBoard's add-application flow: the dialog, and the quiet refresh that follows it racing
// other board writes. Split from JobBoard.spec.ts, whose mocks it repeats.
import { fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import type { MyJob } from '#lib/types.js';
import JobBoard from './JobBoard.svelte';
import { resetUserStores } from '#lib/userResource.svelte.js';

vi.mock('$app/state', () => ({
  page: { data: { locale: 'en' }, url: new URL('http://localhost/my/tracking'), state: {} },
}));
vi.mock('$app/paths', () => ({ resolve: (p: string) => p, base: '', assets: '' }));
vi.mock('$app/navigation', () => ({
  goto: vi.fn(),
  pushState: vi.fn(),
  replaceState: vi.fn(),
}));
vi.mock('#lib/auth.svelte.js', () => ({ isAuthenticated: () => true, currentUser: () => null }));

// EasyMDE stands in as a plain text holder: what is under test is when the board persists
// the notes, not the markdown editor. `typed` is what the next editor will hold.
const editorText = vi.hoisted(() => ({ typed: '' }));
vi.mock('easymde', () => ({
  default: class {
    codemirror = {
      on: () => {},
      getInputField: () => document.createElement('textarea'),
    };
    value() {
      return editorText.typed;
    }
    toTextArea() {}
  },
}));

const {
  untrackApplication,
  listMyJobs,
  getTrackedApplication,
  trackApplication,
  saveJob,
  clearApplicationStage,
  listAppliedCompanySlugs,
  resolveJd,
  markJobApplied,
  getFollowUpDraft,
  recordFollowUp,
} = vi.hoisted(() => ({
  untrackApplication: vi.fn(),
  listMyJobs: vi.fn(),
  getTrackedApplication: vi.fn(),
  trackApplication: vi.fn(),
  saveJob: vi.fn(),
  clearApplicationStage: vi.fn(),
  listAppliedCompanySlugs: vi.fn(),
  resolveJd: vi.fn(),
  markJobApplied: vi.fn(),
  getFollowUpDraft: vi.fn(),
  recordFollowUp: vi.fn(),
}));

vi.mock('#lib/api.js', async () => ({
  ApiError: (await import('#lib/api-core.js')).ApiError,
  api: {
    untrackApplication,
    listMyJobs,
    getTrackedApplication,
    trackApplication,
    saveJob,
    clearApplicationStage,
    listAppliedCompanySlugs,
    resolveJd,
    markJobApplied,
    getFollowUpDraft,
    recordFollowUp,
  },
  isPlanRefusal: () => false,
}));

// No posting: the panel then fetches nothing of its own, which keeps the test on the board.
const application: MyJob = {
  id: 'app-1',
  added_to_board_at: null,
  company_slug: 'acme',
  role_title: 'Backend Engineer',
  job: null,
  viewed_at: '2026-10-01T00:00:00Z',
  saved_at: null,
  applied_at: '2026-10-01T00:00:00Z',
  stage: 'applied',
  notes: null,
  email_count: 0,
  last_activity_at: null,
  days_silent: null,
  silence_state: null,
  followed_up_at: null,
  cv_opened_at: null,
};

beforeEach(() => {
  resetUserStores();
  listAppliedCompanySlugs.mockReset().mockResolvedValue([]);
  clearApplicationStage.mockReset().mockResolvedValue(undefined);
  untrackApplication.mockReset().mockResolvedValue(undefined);
  listMyJobs.mockReset();
  getTrackedApplication.mockReset();
  trackApplication.mockReset();
  resolveJd.mockReset();
  markJobApplied.mockReset().mockResolvedValue({});
  editorText.typed = '';
});

// A row the listing would serve for an application added by link: a posting of its own.
const added = (id: string, slug: string, title: string): MyJob =>
  ({ ...application, id, role_title: title, job: { public_slug: slug, title } }) as unknown as MyJob;

// Adds a job by link through the open dialog, as a user would.
async function addByLink(slug: string) {
  resolveJd.mockResolvedValueOnce(slug);
  await fireEvent.click(screen.getAllByRole('button', { name: 'Add application' })[0] as HTMLElement);
  await fireEvent.input(await screen.findByLabelText(/Link to the job posting/), {
    target: { value: `https://jobs.example.test/${slug}` },
  });
  await fireEvent.click(screen.getByRole('button', { name: 'Add to board' }));
}

describe('JobBoard — adding an application', () => {
  it('opens the dialog from the empty board and shows the card it adds', async () => {
    const card = added('app-2', 'sre-acme-1', 'SRE');
    listMyJobs.mockResolvedValue({ items: [card] });
    render(JobBoard, { initial: [] });

    await addByLink('sre-acme-1');

    await waitFor(() => expect(screen.queryByText('Your board is empty')).toBeNull());
    expect(markJobApplied).toHaveBeenCalledWith('sre-acme-1', undefined);
    expect(listMyJobs).toHaveBeenCalled();
  });

  it('keeps the newest refresh when responses arrive out of order', async () => {
    const first = added('app-2', 'a-1', 'Role A');
    const second = added('app-3', 'b-1', 'Role B');
    let answerFirst: (v: { items: MyJob[] }) => void = () => {};
    let answerSecond: (v: { items: MyJob[] }) => void = () => {};
    listMyJobs
      .mockReturnValueOnce(new Promise((r) => (answerFirst = r)))
      .mockReturnValueOnce(new Promise((r) => (answerSecond = r)));
    render(JobBoard, { initial: [application] });

    await addByLink('a-1');
    await waitFor(() => expect(listMyJobs).toHaveBeenCalledTimes(1));
    await addByLink('b-1');
    await waitFor(() => expect(listMyJobs).toHaveBeenCalledTimes(2));

    // The later request answers first with both cards; the earlier one, older, answers last.
    answerSecond({ items: [application, first, second] });
    await waitFor(() => expect(screen.getByText('Role B')).toBeTruthy());
    answerFirst({ items: [application, first] });
    await new Promise((r) => setTimeout(r, 20));

    expect(screen.getByText('Role A')).toBeTruthy();
    expect(screen.getByText('Role B')).toBeTruthy();
  });

  it('refreshes a new application after an overlapping stage write settles', async () => {
    const card = added('app-2', 'a-1', 'Role A');
    const stale = Promise.withResolvers<{ items: MyJob[] }>();
    const write = Promise.withResolvers<undefined>();
    listMyJobs
      .mockReturnValueOnce(stale.promise)
      .mockResolvedValueOnce({ items: [{ ...application, stage: 'offer' }, card] });
    trackApplication.mockReturnValueOnce(write.promise);
    render(JobBoard, { initial: [application], view: 'list' });

    await addByLink('a-1');
    await waitFor(() => expect(listMyJobs).toHaveBeenCalledTimes(1));
    await fireEvent.change(screen.getByRole('combobox', { name: /stage for Backend Engineer/i }), {
      target: { value: 'offer' },
    });
    expect(trackApplication).toHaveBeenCalledWith('app-1', { stage: 'offer' });
    stale.resolve({ items: [application, card] });
    write.resolve(undefined);

    expect(await screen.findByText('Role A')).toBeTruthy();
    expect(listMyJobs).toHaveBeenCalledTimes(2);
    expect(screen.queryByText(/board couldn't refresh/)).toBeNull();
  });

  it('rebinds a drawer opened while the board refresh is pending', async () => {
    const card = added('app-2', 'a-1', 'Role A');
    const refresh = Promise.withResolvers<{ items: MyJob[] }>();
    listMyJobs.mockReturnValueOnce(refresh.promise);
    trackApplication.mockResolvedValue(undefined);
    render(JobBoard, { initial: [application], view: 'list' });

    await addByLink('a-1');
    await waitFor(() => expect(listMyJobs).toHaveBeenCalledTimes(1));
    await fireEvent.click(screen.getByRole('button', { name: /^Backend Engineer/ }));
    const dialog = await screen.findByRole('dialog');
    refresh.resolve({ items: [application, card] });
    expect(await screen.findByText('Role A')).toBeTruthy();

    await fireEvent.change(within(dialog).getByRole('combobox'), { target: { value: 'screening' } });
    expect(trackApplication).toHaveBeenCalledWith('app-1', { stage: 'screening' });
    await fireEvent.keyDown(window, { key: 'Escape' });
    const picker = screen.getByRole<HTMLSelectElement>('combobox', { name: /stage for Backend Engineer/i });
    expect(picker.value).toBe('screening');
  });

  it('keeps a drawer opened mid-refresh when the listing no longer serves its row', async () => {
    const older = added('app-9', 'old-1', 'Old Role');
    const refresh = Promise.withResolvers<{ items: MyJob[] }>();
    listMyJobs.mockReturnValueOnce(refresh.promise);
    getTrackedApplication.mockResolvedValue({
      job: { public_slug: 'old-1', title: 'Old Role', company_slug: 'acme' },
      viewed_at: null,
      saved_at: null,
      applied_at: '2026-10-01T00:00:00Z',
      stage: 'applied',
      notes: null,
      emails: [],
      followed_up_at: null,
    });
    render(JobBoard, { initial: [application, older], view: 'list' });

    await addByLink('a-1');
    await waitFor(() => expect(listMyJobs).toHaveBeenCalledTimes(1));
    await fireEvent.click(screen.getByRole('button', { name: /^Old Role/ }));
    await screen.findByRole('dialog');
    // The listing leaves the older row out (it is past the first page); the open drawer brings it.
    refresh.resolve({ items: [application, added('app-2', 'a-1', 'Role A')] });

    expect(await screen.findByText('Role A')).toBeTruthy();
    expect(getTrackedApplication).toHaveBeenCalledWith('old-1');
    expect(screen.getByRole('dialog')).toBeTruthy();
  });

  it('keeps a chase recorded while the board refresh is pending', async () => {
    const silent = { ...application, silence_state: 'silent', days_silent: 12 } as MyJob;
    const card = added('app-2', 'a-1', 'Role A');
    const refresh = Promise.withResolvers<{ items: MyJob[] }>();
    // The refresh read the card before the chase; the one that replaces it reads it after.
    listMyJobs
      .mockReturnValueOnce(refresh.promise)
      .mockResolvedValueOnce({ items: [{ ...silent, followed_up_at: '2026-10-20T00:00:00Z' }, card] });
    getFollowUpDraft.mockResolvedValue({ subject: 'Following up', body: 'Hello', days_silent: 12 });
    recordFollowUp.mockResolvedValue(undefined);
    render(JobBoard, { initial: [silent], view: 'list' });

    await addByLink('a-1');
    await waitFor(() => expect(listMyJobs).toHaveBeenCalledTimes(1));
    await fireEvent.click(screen.getByRole('button', { name: /^Backend Engineer/ }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Follow up' }));
    await fireEvent.click(await screen.findByRole('link', { name: 'Gmail' }));
    expect(await screen.findByRole('button', { name: 'Chase again' })).toBeTruthy();

    refresh.resolve({ items: [silent, card] });
    await waitFor(() => expect(listMyJobs).toHaveBeenCalledTimes(2));
    expect(await screen.findByText('Role A')).toBeTruthy();
    expect(screen.getByRole('button', { name: 'Chase again' })).toBeTruthy();
  });

  it('keeps a chase recorded after the board refresh has landed', async () => {
    const silent = { ...application, silence_state: 'silent', days_silent: 12 } as MyJob;
    const card = added('app-2', 'a-1', 'Role A');
    const refresh = Promise.withResolvers<{ items: MyJob[] }>();
    listMyJobs.mockReturnValueOnce(refresh.promise);
    getFollowUpDraft.mockResolvedValue({ subject: 'Following up', body: 'Hello', days_silent: 12 });
    recordFollowUp.mockResolvedValue(undefined);
    render(JobBoard, { initial: [silent], view: 'list' });

    await addByLink('a-1');
    await fireEvent.click(screen.getByRole('button', { name: /^Backend Engineer/ }));
    await fireEvent.click(await screen.findByRole('button', { name: 'Follow up' }));
    refresh.resolve({ items: [silent, card] });
    expect(await screen.findByText('Role A')).toBeTruthy();
    await fireEvent.click(await screen.findByRole('link', { name: 'Gmail' }));

    expect(await screen.findByRole('button', { name: 'Chase again' })).toBeTruthy();
    expect(listMyJobs).toHaveBeenCalledTimes(1);
  });

  it('holds a refresh that lands mid-drag until the card is dropped', async () => {
    const card = added('app-2', 'a-1', 'Role A');
    const refresh = Promise.withResolvers<{ items: MyJob[] }>();
    listMyJobs
      .mockReturnValueOnce(refresh.promise)
      .mockResolvedValueOnce({ items: [{ ...application, stage: 'offer' }, card] });
    trackApplication.mockResolvedValue(undefined);
    render(JobBoard, { initial: [application] });
    const zone = (name: string) =>
      screen.getByRole('region', { name }).querySelector('.overflow-y-auto') as HTMLElement;
    const drag = (name: string, kind: string, items: MyJob[], trigger: string) =>
      fireEvent(zone(name), new CustomEvent(kind, { detail: { items, info: { trigger } } }));

    await addByLink('a-1');
    await waitFor(() => expect(listMyJobs).toHaveBeenCalledTimes(1));
    await drag('Offer', 'consider', [application], 'draggedEntered');
    await drag('Applied', 'consider', [], 'draggedLeft');
    // The stale rows arrive while the card hangs over Offer: they must not put it back.
    refresh.resolve({ items: [application, card] });
    await new Promise((r) => setTimeout(r, 20));
    expect(within(screen.getByRole('region', { name: 'Offer' })).getByText('Backend Engineer')).toBeTruthy();
    expect(listMyJobs).toHaveBeenCalledTimes(1);

    await drag('Offer', 'finalize', [application], 'droppedIntoZone');
    await drag('Applied', 'finalize', [], 'droppedIntoAnother');
    expect(trackApplication).toHaveBeenCalledWith('app-1', { stage: 'offer' });
    expect(await screen.findByText('Role A')).toBeTruthy();
    expect(listMyJobs).toHaveBeenCalledTimes(2);
    expect(within(screen.getByRole('region', { name: 'Offer' })).getByText('Backend Engineer')).toBeTruthy();
  });

  it('lets a refresh through once a keyboard drag stops without a drop', async () => {
    listMyJobs.mockResolvedValueOnce({ items: [application, added('app-2', 'a-1', 'Role A')] });
    render(JobBoard, { initial: [application] });
    const zone = screen.getByRole('region', { name: 'Applied' }).querySelector('.overflow-y-auto') as HTMLElement;
    const consider = (trigger: string) =>
      fireEvent(zone, new CustomEvent('consider', { detail: { items: [application], info: { trigger } } }));

    // Space then Escape: the library sends two considers and no finalize.
    await consider('dragStarted');
    await consider('dragStopped');
    await addByLink('a-1');

    expect(await screen.findByText('Role A')).toBeTruthy();
  });

  it('leaves the loading state when a failed quiet refresh replaces a blocking one', async () => {
    // A stage write fails while an addition is still resolving: the rollback starts a blocking
    // reload, then the addition's quiet reload follows it. Both fail; the board must say so.
    let release: (slug: string) => void = () => {};
    trackApplication.mockRejectedValue(new Error('refused'));
    let failBlocking: (e: Error) => void = () => {};
    listMyJobs
      .mockReturnValueOnce(new Promise((_, reject) => (failBlocking = reject)))
      .mockRejectedValue(new Error('down'));
    render(JobBoard, { initial: [application], view: 'list' });
    await fireEvent.click(screen.getAllByRole('button', { name: 'Add application' })[0] as HTMLElement);
    resolveJd.mockReturnValueOnce(new Promise<string>((r) => (release = r)));
    await fireEvent.input(await screen.findByLabelText(/Link to the job posting/), {
      target: { value: 'https://jobs.example.test/a-1' },
    });
    await fireEvent.click(screen.getByRole('button', { name: 'Add to board' }));
    await fireEvent.change(screen.getByRole('combobox', { name: /stage for Backend Engineer/i }), {
      target: { value: 'interview' },
    });
    await waitFor(() => expect(listMyJobs).toHaveBeenCalledTimes(1));
    release('a-1');
    // The quiet reload starts and fails while the blocking one is still out; only then does
    // the blocking one fail, and it defers to the newer result.
    await waitFor(() => expect(listMyJobs).toHaveBeenCalledTimes(2));
    await new Promise((r) => setTimeout(r, 20));
    failBlocking(new Error('down'));

    expect(await screen.findByText("Couldn't load your board.")).toBeTruthy();
  });

  it('clears an earlier refresh failure once a later addition shows up', async () => {
    listMyJobs.mockRejectedValueOnce(new Error('down'));
    render(JobBoard, { initial: [application] });

    await addByLink('a-1');
    expect(await screen.findByText(/board couldn't refresh/)).toBeTruthy();

    listMyJobs.mockResolvedValueOnce({ items: [application, added('app-3', 'b-1', 'Role B')] });
    await addByLink('b-1');
    await waitFor(() => expect(screen.getByText('Role B')).toBeTruthy());
    await waitFor(() => expect(screen.queryByText(/board couldn't refresh/)).toBeNull());
  });
});
