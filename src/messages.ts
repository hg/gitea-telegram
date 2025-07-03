import { oauth } from "./consts";

export const msgGiteaCodeEmpty = `
Разрешите приложению доступ к своему аккаунту.
`;

export const msgInvalidChatId = `
Получен некорректный ответ.
Попробуйте ещё раз.
`;

export const msgGiteaAuthFailed = `
Не удалось завершить аутентификацию в Gitea.
`;

export const msgNoUsersToUnsub = `
Вы не подписаны ни на одного пользователя.
`;

export const msgUnsubNotFound = `
Пользоатель не найден.
Возможно, вы уже отписывались.
`;

export const msgUnsubSuccess = `
Вы успешно отписались от оповещений.
`;

export const msgUnsubFailed = `
Не удалось отписаться от оповещений.
Попробуйте ещё раз позже.
`;

export const msgChooseUserToUnsub = `
Выберите пользователя, от которого желаете отписаться.
`;

export const msgTokenCreationFailed = `
Не удалось создать токен.
`;

export const msgLoginOauth = (chatId: number) => `
Чтобы подписаться на уведомления, перейдите на [эту страницу](${oauth.startUrl}/${chatId}).
Вы будете перенаправлены в Gitea.
Разрешите боту доступ к своему аккаунту, нажав красную кнопку.
Не закрывайте страницу в браузере, пока бот не оповестит вас о завершении подписки.
`;

export const msgStopwatchStarted = (name: string) => `
Вы начали выполнение задачи '${name}'.
`;

export const msgStopwatchStopped = (name: string) => `
Вы остановили выполнение задачи '${name}'.
`;

export const msgStopwatchStopFailed = `
Не удалось остановить выполнение задачи.
`;

export const msgStopwatchStartFailed = `
Не удалось начать выполнение задачи.
`;

export const msgUserNotFound = `
Пользователь не найден.
`;

export const msgRequiredInfoNotFound = `
Не удалось найти необходимые сведения в базе данных.
`;

export const msgSubscriptionFailed = `
Не удалось подписаться на уведомления пользователя.
`;

export const msgRequestFailed = `
Не удалось обработать запрос.
`;

export const msgIssueNotFound = `
Задача не найдена.
`;

export const msgCommentUnexpectedResponse = (url: string) => `
Сервер вернул неожиданный ответ.
Возможно, комментарий был сохранён.
Проверьте самостоятельно [через браузер](${url}).
`;

export const msgCommentSaved = (url: string, nicks: string[]) => {
  const msg = `Комментарий [опубликован](${url}).\nЕго можно изменить, отредактировав ваше сообщение выше.`;
  if (nicks.length) {
    const receivers = nicks.map((n) => "`" + n + "`").join(", ");
    return `${msg}\nУведомления получат: ${receivers}.`;
  } else {
    return msg;
  }
};

export const msgCommentEdited = (url: string) => `
Комментарий [обновлён](${url}).
`;

export const msgCommentRequirementsNotFound = `
На это сообщение нельзя ответить.
`;

export const msgCommentDeleted = `
Комментарий удалён.
`;

export const msgCommentNotFound = `
Комментарий не найден.
Возможно, он был удалён.
`;

export const msgEmptyComment = `
Вы отправили пустое сообщение.
`;

export const msgNotFound = `
Вы не выбрали сообщение, на которое желаете ответить.
`;

export const msgIssueUnsubbed = (name: string) => `
Вы успешно отписались от получения уведомлений по задаче '${name}'.
`;

export const msgSubscribed = (username: string) => `
Вы подписаны на уведомления пользователя \`${username}\`.
`;

export const msgDeleteComment = `
🗑 Удалить комментарий
`;

export const msgBeginIssue = `
🕓 начать
`;

export const msgStopIssue = `
🕓 остановить
`;

export const msgUnsubIssue = `
🔕 задачу
`;

export const msgReplyToThisMsg = `
Ответ на это сообщение отправит комментарий в задачу.
`;

export const msgNoSubscriptions = `
У вас нет подписок на уведомления.
`;

export const msgChooseSubscription = `
Выберите подписку.
`;

export const msgUserSettings = (name: string) => `
Настройки подписки ${name}
`;

export const msgTimeOffNotifications = `
📣 Уведомления в нерабочее время
`;

export const msgUnknownSetting = `
Неизвестная настройка.
`;

export const msgSettingToggleFailed = `
Не удалось изменить настройку.
`;

export const msgTimeOffNotificationsDisabled = `
Вы больше не будете получать уведомления в нерабочее время.
`;

export const msgTimeOffNotificationsEnabled = `
Вы подписались на получение уведомлений в нерабочее время.
`;
