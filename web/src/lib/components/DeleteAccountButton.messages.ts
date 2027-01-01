import { defineMessages } from '#lib/i18n/t.js';

// `erased` is named concretely rather than as a vague "your data" — keep each
// item specific when translating too.
export const messages = defineMessages(
  {
    trigger: 'Delete account',
    dialogTitle: 'Delete account',
    warning: 'This permanently erases your account and everything in it. We cannot restore it.',
    erased: [
      'Your CV, its parsed profile and every CV you built or tailored',
      'Your hosted mailbox, connected Gmail and all stored messages',
      'Saved jobs, applications, reminders and match analyses',
      'Your plan and its usage history, saved searches, filters and API keys',
      'Your anonymous community handle',
    ],
    discussionsNote:
      'Discussions you started stay up so replies survive, without your handle. They show as written by a deleted member.',
    subscriptionNote:
      'A plan paid on this website is cancelled with your account. It ends at once and will not renew. Remaining days are not refunded automatically. Apple runs plans bought in the iPhone app: cancel those in App Store settings first, or Apple keeps charging you.',
    confirmPrefix: 'Type',
    confirmSuffix: 'to confirm',
    // The `prompt` handed to ConfirmIdentity: why THIS action is worth confirming.
    confirmPrompt: 'Deleting an account cannot be undone, so we check it is you.',
    cancel: 'Cancel',
    deleting: 'Deleting…',
    confirmDelete: 'Delete account permanently',
    genericError: 'Could not delete your account. Nothing was deleted. Try again.',
  },
  {
    ru: {
      trigger: 'Удалить аккаунт',
      dialogTitle: 'Удалить аккаунт',
      warning: 'Это безвозвратно удалит ваш аккаунт и всё, что с ним связано. Восстановить данные будет невозможно.',
      erased: [
        'Ваше CV, его разобранный профиль и все CV, которые вы создали или адаптировали',
        'Ваш почтовый ящик freehire, подключённый Gmail и все сохранённые сообщения',
        'Сохранённые вакансии, отклики, напоминания и анализы соответствия',
        'Тариф и история его расхода, сохранённые поиски, фильтры и API-ключи',
        'Ваш анонимный ник в сообществе',
      ],
      discussionsNote:
        'Начатые вами обсуждения останутся без вашего ника, чтобы сохранить ответы. Они будут показаны как написанные удалённым участником.',
      subscriptionNote:
        'Подписка, оплаченная на сайте, отменяется вместе с аккаунтом: сразу заканчивается и не продлевается. Деньги за оставшиеся дни автоматически не возвращаются. Подпиской из приложения для iPhone управляет Apple: сначала отмените её в настройках App Store, иначе списания продолжатся.',
      confirmPrefix: 'Введите',
      confirmSuffix: 'для подтверждения',
      confirmPrompt: 'Удаление аккаунта нельзя отменить, поэтому мы проверяем, что это вы.',
      cancel: 'Отмена',
      deleting: 'Удаление…',
      confirmDelete: 'Удалить аккаунт навсегда',
      genericError: 'Не удалось удалить аккаунт. Ничего не удалено. Попробуйте ещё раз.',
    },
  },
);
