import { defineMessages } from '#lib/i18n/t.js';

export const messages = defineMessages(
  {
    headTitle: 'Join a company team — freehire',
    title: 'Join {company} on freehire',
    body: 'You were invited as {email}. Under it you act for {company}: move applications to its vacancies and publish your own.',
    recruiterBody: 'You were invited to recruit for {company}. Sign in as the verified {email} to accept.',
    verifiedEmail: 'Sign in with the invited work email and confirm it.',
    join: 'Join the team',
    joining: 'Joining…',
    dead: 'This invitation link is invalid or expired. Ask your colleague for a new one.',
    previewFailed: 'Could not load the invitation. Check your connection and retry.',
    retry: 'Try again',
    noToken: 'This page opens from an invitation email.',
    alreadyMember: 'Your account already acts for a company, and it can act for only one.',
    error: 'Something went wrong. Try again.',
  },
  {
    ru: {
      headTitle: 'Вступить в команду компании — freehire',
      title: 'Вступить в команду {company} на freehire',
      body: 'Вас пригласили на адрес {email}. С ним вы действуете от имени {company}: ведёте отклики на вакансии и публикуете свои.',
      recruiterBody: 'Вас пригласили работать с откликами {company}. Войдите с подтверждённым адресом {email}.',
      verifiedEmail: 'Войдите с рабочим адресом из приглашения и подтвердите его.',
      join: 'Вступить в команду',
      joining: 'Вступаем…',
      dead: 'Ссылка недействительна или устарела. Попросите у коллеги новую.',
      previewFailed: 'Не удалось загрузить приглашение. Проверьте подключение и повторите.',
      retry: 'Попробовать ещё раз',
      noToken: 'Эта страница открывается по ссылке из письма-приглашения.',
      alreadyMember: 'Ваш аккаунт уже представляет компанию, а может только одну.',
      error: 'Что-то пошло не так. Попробуйте ещё раз.',
    },
  },
);
