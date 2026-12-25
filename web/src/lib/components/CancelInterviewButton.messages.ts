import { defineMessages } from '#lib/i18n/t.js';

export const messages = defineMessages(
  {
    cancel: 'Cancel meeting',
    sure: 'Cancel this meeting? The time reopens and the recruiter is told.',
    confirm: 'Yes, cancel',
    keep: 'Keep it',
    cancelling: 'Cancelling…',
    failed: 'Could not cancel the meeting. It may have started or been cancelled already.',
  },
  {
    ru: {
      cancel: 'Отменить встречу',
      sure: 'Отменить эту встречу? Время освободится, рекрутер получит письмо.',
      confirm: 'Да, отменить',
      keep: 'Оставить',
      cancelling: 'Отмена…',
      failed: 'Не удалось отменить встречу. Возможно, она уже началась или отменена.',
    },
  },
);
