import { defineMessages } from '#lib/i18n/t.js';

// `lead` is a prop supplied by each page (template/typography), translated by that
// page's own catalog — only the part shared by both panes lives here.
export const messages = defineMessages(
  {
    leadSuffix: 'Applies to new CVs only. Existing CVs keep their appearance.',
    loadFailed: 'Could not load your appearance defaults.',
    loading: 'Loading…',
    saveDefaults: 'Save defaults',
    saved: 'Saved.',
  },
  {
    ru: {
      leadSuffix: 'Только для новых резюме. Уже созданные сохраняют своё оформление.',
      loadFailed: 'Не удалось загрузить настройки оформления по умолчанию.',
      loading: 'Загрузка…',
      saveDefaults: 'Сохранить настройки',
      saved: 'Сохранено.',
    },
  },
);
