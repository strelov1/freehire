// The caller's conversations (every kind) and the messaging dock's windows, as one
// module-level store: the dock in the root layout, the buddies Chats tab and every
// "Message" control read the SAME list, so an unread count cannot disagree between two
// surfaces on the same screen.
//
// The dock exists for an account that has at least one conversation. The list itself is
// open to every signed-in account (a non-member simply has none), so it is the only probe:
// never GET /me/buddies, which touches a member's ranking keys and may only run on entering
// that section (internal/engage/buddy/AGENTS.md).
//
// SSR-safe (see UserResource): nothing loads on the server, and the window state is
// only ever written from browser interactions. What survives a reload is which windows
// are open, in sessionStorage — never a message body. Unsent drafts live in memory only
// and go with the session.

import { browser } from '$app/env';
import { api } from '#lib/api.js';
import { sessionStore } from '#lib/browserStorage.js';
import { messageActionFor } from '#lib/buddies.js';
import { BEFORE_EDGE_RELOAD } from '#lib/edgeChallenge.js';
import {
  closeDockWindow,
  dismissalLifted,
  type DockCorner,
  dockCorner,
  dockHiddenOn,
  type DockWindow,
  DraftBook,
  newestMessageAt,
  openDockWindow,
  parseDockWindows,
  pruneDockWindows,
  setDockWindowMinimized,
} from '#lib/messagingDock.js';
import type { Conversation } from '#lib/types.js';
import { UserResource } from '#lib/userResource.svelte.js';

const WINDOWS_KEY = 'hire.messaging-dock-windows';
const DISMISSED_KEY = 'hire.messaging-dock-dismissed';

function readWindows(): DockWindow[] {
  if (!browser) return [];
  try {
    return parseDockWindows(sessionStore()?.getItem(WINDOWS_KEY) ?? null);
  } catch {
    return [];
  }
}

function readDismissed(): number | null {
  if (!browser) return null;
  try {
    const n = Number(sessionStore()?.getItem(DISMISSED_KEY) ?? NaN);
    return Number.isInteger(n) && n >= 0 ? n : null;
  } catch {
    return null;
  }
}

class MessagingDockStore extends UserResource<Conversation[]> {
  #conversations = $state.raw<Conversation[]>([]);
  #windows = $state.raw<DockWindow[]>(readWindows());
  #drafts = new DraftBook();
  /** The newest message time the reader had seen when they closed the dock, or null while
   *  it is not dismissed. Kept for the tab's session; a newer unread message or opening a
   *  conversation lifts it. */
  #dismissedAt = $state<number | null>(readDismissed());
  /** Whether the dock's conversation list is unfolded. */
  expanded = $state(false);
  /** The buddy the first-message dialog is aimed at, or null when it is closed. */
  inviteHandle = $state<string | null>(null);

  /** Whether the dock is needed at all: there is a conversation to show, or a first
   *  message is being written (its dialog lives in the dock). */
  get active(): boolean {
    return this.#conversations.length > 0 || this.inviteHandle !== null;
  }
  get conversations(): Conversation[] {
    return this.#conversations;
  }
  get windows(): DockWindow[] {
    return this.#windows;
  }

  protected load(): Promise<Conversation[]> {
    return api.listConversations();
  }

  protected apply(data: Conversation[]): void {
    this.#conversations = data;
    if (this.#dismissedAt !== null && dismissalLifted(this.#dismissedAt, data)) this.#setDismissed(null);
    // A declined or blocked conversation leaves the list; its window goes with it. Only
    // pruned against a list that was actually read, so a restored window survives until then.
    this.#setWindows(pruneDockWindows(this.#windows, new Set(data.map((c) => c.id))));
  }

  protected clearState(): void {
    this.#conversations = [];
    this.#setWindows([]);
    this.#drafts.clear();
    this.expanded = false;
    this.inviteHandle = null;
    this.#setDismissed(null);
  }

  /** Re-read the list now. Rejects on a failure, so a caller with its own error state can
   *  show it; a poll can ignore it. */
  override async refresh(): Promise<void> {
    await this.reload();
  }

  /** Whether this page has a dock at all, dismissed or not — what keeps the list polling,
   *  so a new message can bring a dismissed dock back. */
  availableOn(pathname: string): boolean {
    return this.#conversations.length > 0 && !dockHiddenOn(pathname);
  }

  /** Whether the dock renders on this page. */
  shownOn(pathname: string): boolean {
    return this.availableOn(pathname) && this.#dismissedAt === null;
  }

  /** Close the whole dock until a new unread message arrives or a conversation is opened. */
  dismiss(): void {
    this.expanded = false;
    // Folded first: a window left open would mount its pane (and mark its conversation
    // read) the moment a new message brings the dock back, unasked.
    this.#setWindows(this.#windows.map((w) => ({ ...w, minimized: true })));
    this.#setDismissed(newestMessageAt(this.#conversations));
  }

  /** How much of the bottom-right corner the dock takes on this page. */
  cornerOn(pathname: string): DockCorner {
    return dockCorner(this.shownOn(pathname), this.expanded, this.#windows);
  }

  conversation(id: number): Conversation | undefined {
    return this.#conversations.find((c) => c.id === id);
  }

  /** Open a conversation's chat window (restoring it when minimized). */
  openConversation(id: number): void {
    this.#setDismissed(null);
    this.#setWindows(openDockWindow(this.#windows, id));
  }

  /** "Message" for a buddy: their conversation's window when one is pending or open,
   *  otherwise the first-message dialog (a conversation closed by a leave is re-invited). */
  messageBuddy(handle: string): void {
    const action = messageActionFor(this.#conversations, handle);
    if (action.kind === 'invite') this.inviteHandle = handle;
    else this.openConversation(action.conversationId);
  }

  /** The first message went out: show the new pending conversation in a window. */
  async invited(conversation: Conversation): Promise<void> {
    this.#conversations = [conversation, ...this.#conversations.filter((c) => c.id !== conversation.id)];
    this.openConversation(conversation.id);
    await this.refresh().catch(() => {
      /* the poll catches up */
    });
  }

  /** The composer text a conversation was left with, kept across minimize and remount. */
  get hasDrafts(): boolean {
    return this.#drafts.hasDrafts;
  }

  draft(id: number): string {
    return this.#drafts.get(id);
  }
  setDraft(id: number, text: string): void {
    this.#drafts.set(id, text);
  }

  close(id: number): void {
    this.#setWindows(closeDockWindow(this.#windows, id));
  }

  setMinimized(id: number, minimized: boolean): void {
    this.#setWindows(setDockWindowMinimized(this.#windows, id, minimized));
  }

  #setDismissed(at: number | null): void {
    this.#dismissedAt = at;
    if (!browser) return;
    try {
      if (at === null) sessionStore()?.removeItem(DISMISSED_KEY);
      else sessionStore()?.setItem(DISMISSED_KEY, String(at));
    } catch {
      /* storage unavailable: the dismissal lasts for this page load */
    }
  }

  #setWindows(windows: DockWindow[]): void {
    this.#windows = windows;
    if (!browser) return;
    try {
      if (windows.length) sessionStore()?.setItem(WINDOWS_KEY, JSON.stringify(windows));
      else sessionStore()?.removeItem(WINDOWS_KEY);
    } catch {
      /* storage unavailable: the windows last for this page load */
    }
  }
}

export const messagingDock = new MessagingDockStore();

if (browser) {
  window.addEventListener(BEFORE_EDGE_RELOAD, (event) => {
    if (messagingDock.hasDrafts) event.preventDefault();
  });
}
