<script lang="ts">
  import { api, ApiError } from '#lib/api.js';
  import { todayIn } from '#lib/mentorshipCalendar.js';
  import { Button, Dialog, Input, Tabs } from '#lib/ui/index.js';
  import { messages } from './AddApplicationDialog.messages';
  import { locale } from '#lib/i18n/currentLocale.svelte.js';
  import { t } from '#lib/i18n/t.js';

  // Puts an application made outside freehire on the tracking board. The job is resolved
  // first (POST /me/jd/resolve: a link a known ATS reads joins the catalogue, anything else
  // becomes a private job only its creator sees), then marked applied on the stated day, so
  // the card is an ordinary application to every view and every personal figure.
  //
  // The parent mounts this to open it and unmounts it on onclose; onadded hands it the new
  // job's slug so the board can reload and announce the card by its resolved title.
  let { onclose, onadded }: { onclose: () => void; onadded: (slug: string) => void } = $props();

  const s = $derived(t(messages, locale()));
  const uid = $props.id();

  // The candidate's own day, not UTC's, so the picker offers the day it is where they are.
  // The bounds mirror the server's believable-date window (not in the future, at most a year
  // back), so the browser's own validation refuses what the server would answer 400 to.
  const timezone = Intl.DateTimeFormat().resolvedOptions().timeZone;
  const today = todayIn(timezone);
  // The server reads a stated day as midnight UTC and refuses one more than 365 days before
  // now, so the earliest day offered is a UTC day too: the local calendar's day a year back
  // can be a day older than that west of Greenwich. 364 days back leaves a day of slack.
  const yearAgo = new Date(Date.now() - 364 * 24 * 60 * 60 * 1000).toISOString().slice(0, 10);

  let mode = $state<'url' | 'text'>('url');
  let url = $state('');
  let role = $state('');
  let company = $state('');
  let description = $state('');
  let appliedOn = $state(today);
  let error = $state<string | null>(null);
  let submitting = $state(false);
  // The job the last attempt resolved, keyed by what it was resolved from. Pasted text and
  // generically scraped links each create a new private job, so a retry after the apply step
  // failed must reuse it rather than leave one orphan per click.
  let resolved: { key: string; slug: string } | null = null;

  let open = $state(true);
  $effect(() => {
    if (!open) onclose();
  });

  function messageFor(e: unknown): string {
    if (e instanceof ApiError && e.status === 422) return s.errors.unreadableLink;
    // Only the apply step answers 400: a date outside the window the server accepts.
    if (e instanceof ApiError && e.status === 400) return s.errors.badDate;
    return s.errors.generic;
  }

  async function submit(e: SubmitEvent) {
    e.preventDefault();
    if (submitting) return;
    error = null;
    submitting = true;
    // The date as validated at submit: the field is held while the requests run, but the
    // snapshot also keeps a slow resolve from changing what was checked.
    const day = appliedOn;
    try {
      // The resolve endpoint takes exactly one of url/text. A job known only by its role and
      // company still needs a text; those two lines are all there is to say about it.
      const input =
        mode === 'url'
          ? { url: url.trim() }
          : {
              text: description.trim() || `${role.trim()} — ${company.trim()}`,
              title: role.trim(),
              company: company.trim(),
            };
      const key = JSON.stringify(input);
      if (resolved?.key !== key) resolved = { key, slug: await api.resolveJd(input) };
      const slug = resolved.slug;
      // Today goes undated, so the server stamps it now. Sent as a day it would be read as
      // midnight UTC, which east of Greenwich is still in the future for the first hours of it.
      //
      // "Today" is read again here, after a resolve that can take long: a dialog left open
      // across midnight must not mistake the day it was opened for the current one.
      await api.markJobApplied(slug, day === todayIn(timezone) ? undefined : day);
      onadded(slug);
      open = false;
    } catch (err) {
      error = messageFor(err);
    } finally {
      submitting = false;
    }
  }

  // The Input primitive's surface, for the one control it cannot be: a textarea.
  const fieldClass =
    'w-full rounded-lg border border-input bg-transparent px-3 transition-colors placeholder:text-muted-foreground focus-visible:border-ring focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring dark:bg-input/30';
</script>

<!-- The fields follow the profile page's look: a small muted label over the control, a
     muted hint under it, and no required/optional markers; the inputs still carry
     `required`, so the browser holds an incomplete form. -->
{#snippet label(id: string, text: string)}
  <label for={id} class="text-xs font-medium text-muted-foreground">{text}</label>
{/snippet}

<!-- Held while the two requests run: closing between them would leave a resolved job with no
     application, and the candidate unsure whether it was added. -->
<Dialog bind:open title={s.title} description={s.description} dismissible={!submitting} class="sm:max-w-lg">
  <form class="flex flex-col gap-4" onsubmit={submit}>
    <!-- Held with the dialog: a field edited mid-request would no longer match what is sent. -->
    <fieldset disabled={submitting} class="m-0 flex min-w-0 flex-col gap-4 border-0 p-0">
      <Tabs
        bind:value={mode}
        tabs={[
          { value: 'url', label: s.tabs.url },
          { value: 'text', label: s.tabs.text },
        ]}
        class="gap-4"
      >
        {#if mode === 'url'}
          <div class="flex flex-col gap-1.5">
            {@render label(`${uid}-url`, s.urlLabel)}
            <Input
              id="{uid}-url"
              bind:value={url}
              type="url"
              inputmode="url"
              autocomplete="off"
              placeholder="https://…"
              required
              aria-describedby="{uid}-url-hint"
              class="w-full"
            />
            <span id="{uid}-url-hint" class="text-xs text-muted-foreground">{s.urlHint}</span>
          </div>
        {:else}
          <div class="flex flex-col gap-4">
            <div class="grid gap-4 sm:grid-cols-2">
              <div class="flex flex-col gap-1.5">
                {@render label(`${uid}-role`, s.roleLabel)}
                <Input id="{uid}-role" bind:value={role} type="text" autocomplete="off" required class="w-full" />
              </div>
              <div class="flex flex-col gap-1.5">
                {@render label(`${uid}-company`, s.companyLabel)}
                <Input
                  id="{uid}-company"
                  bind:value={company}
                  type="text"
                  autocomplete="organization"
                  required
                  class="w-full"
                />
              </div>
            </div>
            <div class="flex flex-col gap-1.5">
              {@render label(`${uid}-text`, s.textLabel)}
              <textarea
                id="{uid}-text"
                bind:value={description}
                rows="5"
                aria-describedby="{uid}-text-hint"
                class="min-h-24 resize-y py-2 {fieldClass}"
              ></textarea>
              <span id="{uid}-text-hint" class="text-xs text-muted-foreground">{s.textHint}</span>
            </div>
          </div>
        {/if}
      </Tabs>

      <div class="flex flex-col gap-1.5 sm:max-w-48">
        {@render label(`${uid}-date`, s.appliedOnLabel)}
        <Input id="{uid}-date" bind:value={appliedOn} type="date" min={yearAgo} max={today} required class="w-full" />
      </div>
    </fieldset>

    {#if error}
      <p role="alert" class="text-sm text-destructive">{error}</p>
    {/if}

    <div class="flex flex-col-reverse gap-2 sm:flex-row sm:justify-end">
      <Button variant="outline" disabled={submitting} onclick={() => (open = false)}>{s.cancel}</Button>
      <Button type="submit" variant="primary" disabled={submitting}>
        {submitting ? s.submitting : s.submit}
      </Button>
    </div>
  </form>
</Dialog>
