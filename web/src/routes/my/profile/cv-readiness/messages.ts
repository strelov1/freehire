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
      title: 'Add your CV to score ATS readiness',
      bodyLead: 'Upload your CV in',
      link: 'your profile',
      bodyTail: "to check ATS readability and this role's keywords.",
    },
    filterDescription: "Compare your CV's keywords against any role, region or seniority.",
    carry: {
      saving: 'Saving your CV and filling your profile…',
      failed: "Couldn't save your CV. Upload it in your profile.",
      profileFailed: 'CV saved. Try again to add its roles and skills to your profile.',
      offerTitle: 'Use the CV you just checked?',
      offerBody: 'Save it and add its roles and skills to your profile.',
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
      filterDescription: 'Сравните ключевые слова резюме с любой ролью, регионом или уровнем.',
      carry: {
        saving: 'Сохраняем резюме и заполняем профиль…',
        failed: 'Не удалось сохранить резюме. Загрузите его в профиле.',
        profileFailed: 'Резюме сохранено. Повторите попытку, чтобы добавить роли и навыки в профиль.',
        offerTitle: 'Использовать резюме, которое вы только что проверили?',
        offerBody: 'Сохраним его и добавим из него роли и навыки в профиль.',
        save: 'Сохранить резюме',
        dismiss: 'Не сейчас',
      },
    },
  },
);
