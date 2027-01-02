import { defineMessages, plurals } from '#lib/i18n/t.js';

export const messages = defineMessages(
  {
    weekdays: ['Mon', 'Tue', 'Wed', 'Thu', 'Fri', 'Sat', 'Sun'],
    previousWeek: 'Previous week',
    nextWeek: 'Next week',
    today: 'Today',
    weekLabel: 'Week',
    loadError: "Couldn't load this week's events.",
    interview: 'Interview',
    entries: plurals({ one: '{count} entry', other: '{count} entries' }),
    interviewScheduledSuffix: ', interview scheduled',
    cancelledSuffix: ' — cancelled',
    unconfirmedSuffix: ' — unconfirmed',
    applicationLink: 'application',
    joinLink: 'join',
    nothingThisDay: 'Nothing happened on this day.',
    connectBanner: {
      lead: 'Connect your calendar to see accepted interviews here, on their day.',
      detail:
        'We store only meetings we can attach to your applications. The rest of your calendar is read and discarded. While our Google app awaits verification, only approved test accounts can connect.',
      cta: 'Connect in Integrations',
    },
  },
  {
    ru: {
      weekdays: ['Пн', 'Вт', 'Ср', 'Чт', 'Пт', 'Сб', 'Вс'],
      previousWeek: 'Предыдущая неделя',
      nextWeek: 'Следующая неделя',
      today: 'Сегодня',
      weekLabel: 'Неделя',
      loadError: 'Не удалось загрузить события этой недели.',
      interview: 'Собеседование',
      entries: plurals({
        one: '{count} запись',
        few: '{count} записи',
        many: '{count} записей',
        other: '{count} записи',
      }),
      interviewScheduledSuffix: ', назначено собеседование',
      cancelledSuffix: ' — отменено',
      unconfirmedSuffix: ' — не подтверждено',
      applicationLink: 'заявка',
      joinLink: 'подключиться',
      nothingThisDay: 'В этот день ничего не было.',
      connectBanner: {
        lead: 'Подключите календарь, и принятые собеседования появятся здесь в свой день.',
        detail:
          'Сохраняются только встречи по вашим заявкам. Остальной календарь читается и отбрасывается. Пока наше приложение Google не проверено, подключиться могут только одобренные тестовые аккаунты.',
        cta: 'Подключить в Интеграциях',
      },
    },
  },
);
