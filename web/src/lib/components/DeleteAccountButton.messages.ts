import { defineMessages } from '#lib/i18n/t.js';

// `erased` is named concretely rather than as a vague "your data" — keep each
// item specific when translating too.
export const messages = defineMessages(
  {
    trigger: 'Delete account',
    dialogTitle: 'Delete account',
    warning:
      'This permanently erases your account and everything in it. It cannot be undone, and we cannot restore any of it afterwards.',
    erased: [
      'Your CV, its parsed profile and every CV you built or tailored',
      'Your hosted mailbox, connected Gmail and all stored messages',
      'Saved jobs, applications, reminders and match analyses',
      'Your plan and its usage history, saved searches, filters and API keys',
      'Your anonymous community handle',
    ],
    discussionsNote:
      "Discussions you started stay up so other members don't lose their replies, but your handle is removed from them — they are shown as written by a deleted member.",
    subscriptionNote:
      'A plan you pay for on this website is cancelled together with your account: it ends right away and will not renew. The days left are not refunded automatically. A plan bought in the iPhone app is run by Apple: cancel it in your App Store settings first, or Apple will keep charging you.',
    confirmPrefix: 'Type',
    confirmSuffix: 'to confirm',
    // The `prompt` handed to ConfirmIdentity: why THIS action is worth confirming.
    confirmPrompt: 'Deleting an account cannot be undone, so we check it is you.',
    cancel: 'Cancel',
    deleting: 'Deleting…',
    confirmDelete: 'Delete account permanently',
    genericError: 'Could not delete your account. Nothing was deleted — please try again.',
  },
  {
    ru: {
      trigger: 'Удалить аккаунт',
      dialogTitle: 'Удалить аккаунт',
      warning:
        'Это безвозвратно удалит ваш аккаунт и всё, что с ним связано. Это действие нельзя отменить, и восстановить данные будет невозможно.',
      erased: [
        'Ваше CV, его разобранный профиль и все CV, которые вы создали или адаптировали',
        'Ваш почтовый ящик freehire, подключённый Gmail и все сохранённые сообщения',
        'Сохранённые вакансии, отклики, напоминания и анализы соответствия',
        'Тариф и история его расхода, сохранённые поиски, фильтры и API-ключи',
        'Ваш анонимный ник в сообществе',
      ],
      discussionsNote:
        'Начатые вами обсуждения останутся видны, чтобы другие участники не потеряли свои ответы, но ваш ник будет из них убран — они будут показаны как написанные удалённым участником.',
      subscriptionNote:
        'Подписка, оплаченная на сайте, отменяется вместе с аккаунтом: она заканчивается сразу и больше не продлевается. Деньги за оставшиеся дни автоматически не возвращаются. Подпиской из приложения для iPhone управляет Apple: сначала отмените её в настройках App Store, иначе Apple продолжит списывать деньги.',
      confirmPrefix: 'Введите',
      confirmSuffix: 'для подтверждения',
      confirmPrompt: 'Удаление аккаунта нельзя отменить, поэтому мы проверяем, что это вы.',
      cancel: 'Отмена',
      deleting: 'Удаление…',
      confirmDelete: 'Удалить аккаунт навсегда',
      genericError: 'Не удалось удалить аккаунт. Ничего не было удалено — попробуйте ещё раз.',
    },
  },
);
