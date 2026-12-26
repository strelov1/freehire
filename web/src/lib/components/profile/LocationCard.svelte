<script lang="ts">
  // "Where & how I want to work" as its own view — work format, base country/city, remote
  // reach, relocation — autosaving on every change straight to profileStore, the same way
  // the Roles card and the Skills view do. The save state belongs to the caller, which shows
  // it on the section heading. The fields stay live while a save runs: the store writes the
  // answers in order, and a click that also leaves the base field must not be lost to the save
  // it starts.
  import { profileStore } from '#lib/profile.svelte.js';
  import {
    buildLocationPreferences,
    locationFields,
    type LocationEdit,
    type LocationFields,
  } from '#lib/profileLocation.js';
  import type { SaveStatus } from '#lib/saveStatus.svelte.js';
  import type { UserProfile } from '#lib/types.js';
  import LocationPreferencesFields from './LocationPreferencesFields.svelte';

  let {
    profile,
    status,
    onProfileChanged,
  }: { profile: UserProfile; status: SaveStatus; onProfileChanged?: () => void } = $props();

  // The saved answers. The server forgets the answer to a question that the formats hide, so the
  // last one known here (`last`) stays among them and comes back with its question.
  let last: LocationFields | undefined;
  let known = $derived(locationFields(profile.location_preferences, last));
  $effect(() => {
    last = known;
  });

  // The answers given here that are not saved yet, oldest first. A save makes them to what is
  // stored by then, so it puts back nothing else that this card showed. After a failure they
  // stay on screen, for Retry or the next save to make.
  let unsaved = $state.raw<LocationEdit[]>([]);
  const withUnsaved = (answers: LocationFields) => unsaved.reduce((next, edit) => edit(next), answers);

  function save(edit: LocationEdit) {
    unsaved = [...unsaved, edit];
    void status.run(async () => {
      let sent: LocationEdit[] = [];
      let saving: LocationFields | undefined;
      const row = await profileStore.updateLocation((stored) => {
        sent = unsaved;
        saving = withUnsaved(locationFields(stored, last));
        return buildLocationPreferences(saving);
      });
      known = locationFields(row.location_preferences, saving);
      unsaved = unsaved.filter((other) => !sent.includes(other));
      onProfileChanged?.();
    });
  }
</script>

<LocationPreferencesFields fields={withUnsaved(known)} derivedLocation={profile.derived_location} onEdit={save} />
