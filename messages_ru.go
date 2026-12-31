package main

// Keep spacing and Telegram markup in the translated strings.
var russian = messageCatalog{
	giteaCodeEmpty: `
Разрешите приложению доступ к своему аккаунту.
`,
	invalidChatID: `
Получен некорректный ответ.
Попробуйте ещё раз.
`,
	giteaAuthFailed: `
Не удалось завершить аутентификацию в Gitea.
`,
	noUsersToUnsub: `
Вы не подписаны ни на одного пользователя.
`,
	unsubNotFound: `
Пользоатель не найден.
Возможно, вы уже отписывались.
`,
	unsubSuccess: `
Вы успешно отписались от оповещений.
`,
	unsubFailed: `
Не удалось отписаться от оповещений.
Попробуйте ещё раз позже.
`,
	chooseUserToUnsub: `
Выберите пользователя, от которого желаете отписаться.
`,
	tokenCreationFailed: `
Не удалось создать токен.
`,
	stopwatchStopFailed: `
Не удалось остановить выполнение задачи.
`,
	stopwatchStartFailed: `
Не удалось начать выполнение задачи.
`,
	userNotFound: `
Пользователь не найден.
`,
	requiredInfoNotFound: `
Не удалось найти необходимые сведения в базе данных.
`,
	requestFailed: `
Не удалось обработать запрос.
`,
	issueNotFound: `
Задача не найдена.
`,
	commentRequirementsNotFound: `
На это сообщение нельзя ответить.
`,
	commentDeleted: `
Комментарий удалён.
`,
	commentNotFound: `
Комментарий не найден.
Возможно, он был удалён.
`,
	emptyComment: `
Вы отправили пустое сообщение.
`,
	notFound: `
Вы не выбрали сообщение, на которое желаете ответить.
`,
	deleteComment: `
Удалить комментарий
`,
	beginIssue: `
Начать таймер
`,
	stopIssue: `
Остановить таймер
`,
	unsubIssue: `
Отписаться
`,
	noSubscriptions: `
У вас нет подписок на уведомления.
`,
	chooseSubscription: `
Выберите подписку.
`,
	timeOffNotifications: `
Уведомления в нерабочее время
`,
	unknownSetting: `
Неизвестная настройка.
`,
	settingToggleFailed: `
Не удалось изменить настройку.
`,
	timeOffNotificationsDisabled: `
Вы больше не будете получать уведомления в нерабочее время.
`,
	timeOffNotificationsEnabled: `
Вы подписались на получение уведомлений в нерабочее время.
`,
	loginOAuthFormat: `
Чтобы подписаться на уведомления, перейдите на [эту страницу](%s/%d).
Вы будете перенаправлены в Gitea.
Разрешите боту доступ к своему аккаунту, нажав красную кнопку.
Не закрывайте страницу в браузере, пока бот не оповестит вас о завершении подписки.
`,
	stopwatchStartedFormat: `
Вы начали выполнение задачи '%s'.
`,
	stopwatchStoppedFormat: `
Вы остановили выполнение задачи '%s'.
`,
	commentUnexpectedResponseFormat: `
Сервер вернул неожиданный ответ.
Возможно, комментарий был сохранён.
Проверьте самостоятельно [через браузер](%s).
`,
	commentSavedFormat:     "Комментарий [опубликован](%s).\nЕго можно изменить, отредактировав ваше сообщение выше.",
	commentReceiversFormat: "\nУведомления получат: %s.",
	commentEditedFormat: `
Комментарий [обновлён](%s).
`,
	issueUnsubbedFormat: `
Вы успешно отписались от получения уведомлений по задаче '%s'.
`,
	subscribedFormat: "\nВы подписаны на уведомления пользователя `%s`.\n",
	userSettingsFormat: `
Настройки подписки %s
`,
	notFoundPage:             "Not Found",
	helpCommandFormat:        "/%s — %s\n",
	helpDescription:          "получить справку",
	subscribeDescription:     "подписаться на уведомления",
	unsubscribeDescription:   "отписаться от уведомлений",
	settingsDescription:      "изменение настроек подписки",
	commentEvent:             "Комментарий",
	pullReopenedEvent:        "PR переоткрыт",
	issueReopenedEvent:       "Задача переоткрыта",
	pullCloseEvent:           "Закрыт PR",
	issueCloseEvent:          "Закрыта задача",
	assignEvent:              "Назначен ответственный",
	reviewRequestedEvent:     "Запрос review",
	reviewDismissedEvent:     "Ваш review отклонён",
	reviewPostedEvent:        "Опубликован review",
	codeCommentEvent:         "Комментарий к коду",
	pullMergedEvent:          "PR слит",
	pullClosed:               "PR закрыт",
	issueClosed:              "Задача закрыта",
	newPull:                  "Новый PR",
	newIssue:                 "Новая задача",
	notificationAuthorFormat: " от %s",
	notificationIssueFormat:  "#%d «%s»",
	notificationHeaderFormat: "в %s%s\n<b>%s:</b> %s",
	fileAttachmentFormat:     "(файл ↓ №%d)",
	imageAttachmentFormat:    "(изображение ↓ №%d)",
	truncationMarker:         "\n… (обрезано)",
}
