import { defineMessages } from '#lib/i18n/t.js';

export const messages = defineMessages(
  {
    title: 'Connected devices',
    intro: 'MCP clients you approved to act as your freehire account, such as Claude, Grok Build or ChatGPT.',
    ask: {
      title: 'What to ask your agent',
      intro: 'Once a client is connected, try one of these.',
      examples: [
        'Find jobs for my profile.',
        "What's new in my job alerts?",
        'Prepare applications for my saved jobs, and do not send any until I approve.',
        'Help me set up my job-search profile.',
      ],
    },
    agentsMayApply: {
      label: 'Let connected agents apply for me',
      detail:
        'A connected client can start auto-apply, answer its questions with your saved answers, then approve the application and send it to the employer in your name.',
    },
    errors: {
      permissionLoad: "Couldn't load this setting.",
      permissionSave: "Couldn't save this setting. Try again.",
      confirmFirst: 'Confirm it is you before revoking a connection.',
      loadError: "Couldn't load your connected devices.",
      revokeFailed: 'Could not revoke this connection. Try again.',
    },
    list: {
      empty: 'No connected devices yet.',
      createdPrefix: 'Connected',
      lastUsedPrefix: 'last used',
      neverUsed: 'never used',
      revoke: 'Revoke',
    },
    revokeDialog: {
      // "Revoke "<client name>"?" — the component supplies the quoted name.
      titlePrefix: 'Revoke',
      titleSuffix: '?',
      description: 'This client will lose access to your account.',
      confirmPrompt: 'Revoking access is a security change, so we check it is you.',
      confirmLabel: 'Revoke',
    },
  },
  {
    ru: {
      title: 'Подключённые устройства',
      intro:
        'MCP-клиенты, которым вы разрешили действовать от имени аккаунта freehire, например Claude, Grok Build или ChatGPT.',
      ask: {
        title: 'Что попросить у агента',
        intro: 'Когда клиент подключён, попробуйте один из запросов.',
        examples: [
          'Найди вакансии под мой профиль.',
          'Что нового в моих подписках на вакансии?',
          'Подготовь отклики на сохранённые вакансии и ничего не отправляй, пока я не одобрю.',
          'Помоги заполнить мой профиль для поиска работы.',
        ],
      },
      agentsMayApply: {
        label: 'Разрешить подключённым агентам откликаться за меня',
        detail:
          'Подключённый клиент сможет запускать автоотклик, отвечать на анкету вашими сохранёнными ответами, одобрять и отправлять заявку работодателю от вашего имени.',
      },
      errors: {
        permissionLoad: 'Не удалось загрузить эту настройку.',
        permissionSave: 'Не удалось сохранить настройку. Попробуйте ещё раз.',
        confirmFirst: 'Подтвердите, что это вы, прежде чем отзывать доступ.',
        loadError: 'Не удалось загрузить список подключённых устройств.',
        revokeFailed: 'Не удалось отозвать доступ. Попробуйте ещё раз.',
      },
      list: {
        empty: 'Пока нет подключённых устройств.',
        createdPrefix: 'Подключено',
        lastUsedPrefix: 'последний раз использован',
        neverUsed: 'ни разу не использован',
        revoke: 'Отозвать',
      },
      revokeDialog: {
        titlePrefix: 'Отозвать',
        titleSuffix: '?',
        description: 'Этот клиент потеряет доступ к вашему аккаунту.',
        confirmPrompt: 'Отзыв доступа — изменение настроек безопасности, поэтому мы проверяем, что это вы.',
        confirmLabel: 'Отозвать',
      },
    },
  },
);
