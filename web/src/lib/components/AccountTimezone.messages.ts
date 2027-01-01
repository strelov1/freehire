import { defineMessages } from '#lib/i18n/t.js';

// IANA zone identifiers themselves (e.g. `Europe/Moscow`) are not catalog keys —
// they're stable wire values Go's time.LoadLocation reads back, not prose.
export const messages = defineMessages(
  {
    heading: 'Timezone',
    description: 'Sets your daily alert digest and quiet hours to local time.',
    selectPlaceholder: 'Select a timezone',
  },
  {
    ru: {
      heading: 'Часовой пояс',
      description: 'Дайджест алертов и тихие часы идут по вашему местному времени.',
      selectPlaceholder: 'Выберите часовой пояс',
    },
  },
);
