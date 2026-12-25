import { defineMessages } from '#lib/i18n/t.js';

// `ATSReportView` (the report body itself, shared with the public `/roast` page) is
// out of scope here — deferred the same way `JobRow` was in `i18n-my-account-fanout`.
// This covers only the page's own chrome: the review action, load states, and the
// no-CV prompt.
export const messages = defineMessages(
  {
    headTitle: 'CV readiness — freehire',
    title: 'CV readiness',
    runReview: 'Run AI review',
    reRunReview: 'Re-run AI review',
    reviewing: 'Reviewing…',
    reviewUnavailable: 'AI review is not available right now.',
    reviewNeedsPlan: 'AI review is part of a paid plan.',
    loadError: "Couldn't load the report.",
    noCv: {
      title: 'Add your CV to score its ATS readiness',
      bodyLead: 'Upload your CV in',
      link: 'your profile',
      bodyTail: "to check ATS readability and this role's keywords.",
    },
    filterDescription: "Compare your CV's keyword strength against a role, region or seniority you choose.",
    carry: {
      saving: 'Saving the CV you just checked and filling your profile from it…',
      failed: "Couldn't save the CV you checked. Upload it in your profile.",
      profileFailed: 'CV saved. Try again to add its roles and skills to your profile.',
      offerTitle: 'Use the CV you just checked?',
      offerBody: 'Save it to this account and add its roles and skills to your profile.',
      save: 'Save CV',
      dismiss: 'Not now',
    },
  },
  {
    ru: {
      headTitle: 'Готовность резюме для ATS — freehire',
      title: 'Готовность резюме для ATS',
      runReview: 'Запустить AI-проверку',
      reRunReview: 'Запустить AI-проверку повторно',
      reviewing: 'Проверяем…',
      reviewUnavailable: 'AI-проверка сейчас недоступна.',
      reviewNeedsPlan: 'AI-проверка входит в платный план.',
      loadError: 'Не удалось загрузить отчёт.',
      noCv: {
        title: 'Добавьте резюме, чтобы оценить его готовность для ATS',
        bodyLead: 'Загрузите резюме в',
        link: 'профиле',
        bodyTail: 'чтобы проверить читаемость для ATS и совпадение с ключевыми словами этой роли.',
      },
      filterDescription:
        'Сравните, насколько ключевые слова вашего резюме совпадают с ролью, регионом или уровнем, которые вы выберете.',
      carry: {
        saving: 'Сохраняем резюме, которое вы только что проверили, и заполняем по нему профиль…',
        failed: 'Не удалось сохранить проверенное резюме. Загрузите его в профиле.',
        profileFailed: 'Резюме сохранено. Повторите попытку, чтобы добавить роли и навыки в профиль.',
        offerTitle: 'Использовать резюме, которое вы только что проверили?',
        offerBody: 'Сохраним его в этом аккаунте и добавим роли и навыки из него в профиль.',
        save: 'Сохранить резюме',
        dismiss: 'Не сейчас',
      },
    },
  },
);
