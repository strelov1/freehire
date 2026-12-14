<script lang="ts">
  // The guest's "Save" on the onboarding results: one email field, and the mailed code signs
  // in or creates the account in place. The page carries a new account straight away; an
  // existing one gets the explicit save, as on the way back from the sign-in page (see
  // `arrivalAction`). Other ways in (OAuth, a password) go through the sign-in page.
  import EmailCodeSignIn from '#lib/components/EmailCodeSignIn.svelte';

  interface Props {
    onsignedin: (created: boolean) => void | Promise<void>;
    onotherway: () => void;
  }
  let { onsignedin, onotherway }: Props = $props();
</script>

<div class="flex w-full flex-col gap-1 sm:w-auto sm:min-w-96">
  <EmailCodeSignIn submitLabel="Save my matches" layout="row" {onsignedin} />
  <button
    type="button"
    class="self-start text-xs text-muted-foreground underline-offset-4 hover:text-foreground hover:underline"
    onclick={onotherway}
  >
    Other ways to sign up
  </button>
</div>
