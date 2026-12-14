import { defineMessages } from '#lib/i18n/t.js';

export const messages = defineMessages(
  {
    title: 'Add an application',
    description: 'Track a job you applied to outside freehire.',
    tabs: { url: 'Job link', text: 'Paste details' },
    urlLabel: 'Link to the job posting',
    urlHint: 'We read the role and the company from the page.',
    roleLabel: 'Role',
    companyLabel: 'Company',
    textLabel: 'Job description',
    textHint: 'Keeps the description at hand after the posting is taken down.',
    appliedOnLabel: 'Applied on',
    cancel: 'Cancel',
    submit: 'Add to board',
    submitting: 'Adding…',
    errors: {
      unreadableLink: "We couldn't read a job from that link. Paste the details instead.",
      badDate: 'That date is outside the last year. Pick the day you applied.',
      generic: "Couldn't add the application. Try again.",
    },
  },
  {
    ru: {
      title: 'Добавить заявку',
      description: 'Отслеживайте вакансию, на которую вы откликнулись вне freehire.',
      tabs: { url: 'Ссылка на вакансию', text: 'Ввести вручную' },
      urlLabel: 'Ссылка на вакансию',
      urlHint: 'Роль и компанию мы прочитаем со страницы.',
      roleLabel: 'Роль',
      companyLabel: 'Компания',
      textLabel: 'Описание вакансии',
      textHint: 'Описание останется у вас, даже когда вакансию снимут.',
      appliedOnLabel: 'Дата отклика',
      cancel: 'Отмена',
      submit: 'Добавить на доску',
      submitting: 'Добавляем…',
      errors: {
        unreadableLink: 'Не удалось прочитать вакансию по этой ссылке. Введите данные вручную.',
        badDate: 'Дата вне последнего года. Укажите день отклика.',
        generic: 'Не удалось добавить заявку. Попробуйте ещё раз.',
      },
    },
  },
);
