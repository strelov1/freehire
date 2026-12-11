import { defineMessages } from '#lib/i18n/t.js';

// One catalogue for the confirmation block itself. The sentence explaining WHY a
// particular action needs confirming stays with that action — an API key and a deleted
// account are not dangerous for the same reason — and is passed in as `prompt`.
export const messages = defineMessages(
  {
    heading: 'Confirm it is you',
    passwordLabel: 'Password',
    providersLoading: 'Loading your sign-in providers…',
    providersError: 'Could not load your sign-in providers.',
    retry: 'Try again',
    // Split around the provider name, which is a brand and never translated.
    confirmWithPrefix: 'Confirm with',
    returnNote: 'We will bring you back here.',
    // Rendered as "Identity confirmed · 9:41". The remaining time is deliberately a bare
    // clock with no word beside it: English puts "left" after the number and Russian puts
    // "осталось" before it, and a prefix/suffix pair to straddle that would be two empty
    // strings in one locale each. A bare duration reads correctly in every language.
    confirmed: 'Identity confirmed',
    // A passwordless account can always confirm with a code mailed to its own address.
    emailCode: 'Email me a code',
    codeSent: 'We sent a 6-digit code to your email.',
    codeLabel: 'Code from the email',
    confirmCode: 'Confirm',
    codeRequired: 'Enter the 6-digit code from the email.',
    confirmFirst: 'Confirm it is you first.',
    wrongCode: 'That code is wrong or has expired.',
    codeSendFailed: 'Could not send a code. Try again in a minute.',
    sendAnotherCode: 'Send a new code',
    codeRecent: 'A code was sent a moment ago. Enter it, or send a new one in a minute.',
    tooManyCodes: 'Too many codes were sent this hour. Enter a recent one, or try again in an hour.',
    passwordRequired: 'Enter your password to confirm.',
    wrongPassword: 'That password is not right.',
    // Shown when the server rejects a proof this component believed was held.
    refused: 'Please confirm it is you again.',
  },
  {
    ru: {
      heading: 'Подтвердите, что это вы',
      passwordLabel: 'Пароль',
      providersLoading: 'Загружаем ваши способы входа…',
      providersError: 'Не удалось загрузить ваши способы входа.',
      retry: 'Попробовать ещё раз',
      confirmWithPrefix: 'Подтвердить через',
      returnNote: 'Мы вернём вас сюда.',
      confirmed: 'Личность подтверждена',
      emailCode: 'Прислать код на почту',
      codeSent: 'Мы отправили 6-значный код на вашу почту.',
      codeLabel: 'Код из письма',
      confirmCode: 'Подтвердить',
      codeRequired: 'Введите 6-значный код из письма.',
      confirmFirst: 'Сначала подтвердите, что это вы.',
      wrongCode: 'Код неверный или истёк.',
      codeSendFailed: 'Не удалось отправить код. Попробуйте через минуту.',
      sendAnotherCode: 'Прислать новый код',
      codeRecent: 'Код отправлен только что. Введите его или запросите новый через минуту.',
      tooManyCodes: 'За этот час отправлено слишком много кодов. Введите недавний или попробуйте через час.',
    },
  },
);
