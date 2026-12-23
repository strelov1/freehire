<script lang="ts">
  import { resolve } from '$app/paths';
  import {
    AlertTriangle,
    Archive,
    Bell,
    CalendarClock,
    CheckCircle2,
    Clock,
    FileText,
    Heart,
    MessageCircle,
    MessagesSquare,
    Search,
    Target,
    XCircle,
  } from '@lucide/svelte';
  import { notificationCenter } from '#lib/notificationCenter.svelte.js';
  import { notificationTarget } from '#lib/notificationTarget.js';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { timeAgo } from '#lib/utils.js';
  import { cn } from '#lib/ui/index.js';
  import type { NotificationItem, NotificationKind } from '#lib/types.js';

  // One notification-center row, shared by the header bell's dropdown and the
  // full /my/notifications history list so the two never drift. Renders as a
  // real `<a href>` when it has somewhere to go (ctrl/cmd-click, middle-click,
  // "open in new tab", and hover-preview all work as a browser expects), or a
  // plain button when it doesn't (a multi-job digest — nothing to open, but the
  // tap should still mark it read).

  let { item, onactivate }: { item: NotificationItem; onactivate?: () => void } = $props();

  const KIND_ICON: Record<NotificationKind, typeof Bell> = {
    subscription_digest: Search,
    reminder: Clock,
    nudge_follow_up: MessageCircle,
    nudge_interview_prep: Target,
    nudge_job_closed: Archive,
    nudge_auto_apply_submitted: CheckCircle2,
    nudge_auto_apply_blocked: AlertTriangle,
    nudge_auto_apply_failed: XCircle,
    auto_apply_tailor_ready: FileText,
    auto_apply_ready_for_review: FileText,
    auto_apply_tailoring_failed: AlertTriangle,
    buddy_mock_booked: CalendarClock,
    buddy_mock_cancelled: CalendarClock,
    buddy_mock_reminder: CalendarClock,
    buddy_reaction: Heart,
    buddy_message: MessagesSquare,
    buddy_invitation: MessagesSquare,
    booking_link_cancelled: CalendarClock,
  };

  const target = $derived(notificationTarget(item));
  const href = $derived(hrefFor(target));

  function hrefFor(t: typeof target): string | null {
    switch (t.kind) {
      case 'job':
        return resolve('/jobs/[slug]', { slug: t.slug });
      case 'tracking':
        // A slug opens the same deep-link route the inbox already uses
        // (/my/tracking/[id] — see JobBoard.svelte's own initialId prop) so the
        // board paints with that application's drawer open, not just the board.
        if (!t.slug) return resolve('/my/tracking');
        return t.chat
          ? resolve('/my/tracking/[id]?tab=auto_apply', { id: t.slug })
          : resolve('/my/tracking/[id]', { id: t.slug });
      case 'digest':
        return resolve('/my/notifications/[id]/jobs', { id: String(t.id) });
      case 'tailor':
        return resolve('/tailor/[slug]', { slug: t.slug });
      case 'mocks':
        return resolve('/buddies/mocks');
      case 'interviews':
        return resolve('/my/interviews');
      case 'buddies':
        return resolve('/buddies');
      case 'buddy_chats':
        return resolve('/buddies/chats');
      case 'none':
        return null;
    }
  }
  const unread = $derived(item.read_at == null);
  const Icon = $derived(KIND_ICON[item.kind]);

  const rowClass = $derived(
    cn(
      'flex w-full items-start gap-3 border-b border-border px-3 py-3 text-left transition-colors last:border-b-0 hover:bg-accent/50',
      unread && 'bg-brand/5',
    ),
  );

  // The click always marks read; navigation (if any) proceeds via the anchor's
  // own href — nothing here calls goto() or preventDefault()s the click.
  function activate() {
    void notificationCenter.markRead(item.id);
    onactivate?.();
  }
</script>

{#snippet body()}
  <Icon class="mt-0.5 size-4 shrink-0 text-muted-foreground" aria-hidden="true" />
  <span class="min-w-0 flex-1">
    <span class={cn('block text-sm', unread ? 'font-semibold text-foreground' : 'font-medium text-foreground')}>
      {item.title}
    </span>
    <span class="mt-0.5 block text-xs text-muted-foreground">{item.body}</span>
    <span class="mt-1 block text-[11px] text-muted-foreground">{timeAgo(item.created_at, locale())}</span>
  </span>
  {#if unread}
    <span class="sr-only">unread</span>
    <span class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-brand" aria-hidden="true"></span>
  {/if}
{/snippet}

{#if href}
  <!-- eslint-disable-next-line svelte/no-navigation-without-resolve -- href is built from resolve() above; the rule can't see through the $derived indirection -->
  <a {href} onclick={activate} class={rowClass}>
    {@render body()}
  </a>
{:else}
  <button type="button" onclick={activate} class={rowClass}>
    {@render body()}
  </button>
{/if}
