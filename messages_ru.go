package main

import "github.com/hg/gitea-telegram/internal/telegram"

var russian = messageCatalog{
	giteaCodeEmpty:               "Разрешите приложению доступ к своему аккаунту.",
	invalidChatID:                "Получен некорректный ответ.\nПопробуйте ещё раз.",
	giteaAuthFailed:              "Не удалось завершить аутентификацию в Gitea.",
	noUsersToUnsub:               "Вы не подписаны ни на одного пользователя.",
	unsubNotFound:                "Пользоатель не найден.\nВозможно, вы уже отписывались.",
	unsubSuccess:                 "Вы успешно отписались от оповещений.",
	unsubFailed:                  "Не удалось отписаться от оповещений.\nПопробуйте ещё раз позже.",
	chooseUserToUnsub:            "Выберите пользователя, от которого желаете отписаться.",
	tokenCreationFailed:          "Не удалось создать токен.",
	stopwatchStopFailed:          "Не удалось остановить выполнение задачи.",
	stopwatchStartFailed:         "Не удалось начать выполнение задачи.",
	userNotFound:                 "Пользователь не найден.",
	requiredInfoNotFound:         "Не удалось найти необходимые сведения в базе данных.",
	requestFailed:                "Не удалось обработать запрос.",
	issueNotFound:                "Задача не найдена.",
	commentRequirementsNotFound:  "На это сообщение нельзя ответить.",
	commentDeleted:               "Комментарий удалён.",
	commentNotFound:              "Комментарий не найден.\nВозможно, он был удалён.",
	emptyComment:                 "Вы отправили пустое сообщение.",
	notFound:                     "Вы не выбрали сообщение, на которое желаете ответить.",
	deleteComment:                "Удалить комментарий",
	beginIssue:                   "Начать таймер",
	stopIssue:                    "Остановить таймер",
	unsubIssue:                   "Отписаться",
	noSubscriptions:              "У вас нет подписок на уведомления.",
	chooseSubscription:           "Выберите подписку.",
	timeOffNotifications:         "Уведомления в нерабочее время",
	unknownSetting:               "Неизвестная настройка.",
	settingToggleFailed:          "Не удалось изменить настройку.",
	timeOffNotificationsDisabled: "Вы больше не будете получать уведомления в нерабочее время.",
	timeOffNotificationsEnabled:  "Вы подписались на получение уведомлений в нерабочее время.",
	loginOAuth: compileMessage[linkMessage]("loginOAuth", `Чтобы подписаться на уведомления, перейдите на [эту страницу]({{.URL}}).
Вы будете перенаправлены в Gitea.
Разрешите боту доступ к своему аккаунту, нажав красную кнопку.
Не закрывайте страницу в браузере, пока бот не оповестит вас о завершении подписки.`),
	stopwatchStarted: compileMessage[issueMessage]("stopwatchStarted", "Вы начали выполнение задачи '{{.Title}}'."),
	stopwatchStopped: compileMessage[issueMessage]("stopwatchStopped", "Вы остановили выполнение задачи '{{.Title}}'."),
	commentUnexpectedResponse: compileMessage[linkMessage]("commentUnexpectedResponse", `Сервер вернул неожиданный ответ.
Возможно, комментарий был сохранён.
Проверьте самостоятельно [через браузер]({{.URL}}).`),
	commentSaved: compileMessage[postedCommentMessage]("commentSaved",
		"Комментарий [опубликован]({{.URL}}).\n"+
			"Его можно изменить, отредактировав ваше сообщение выше.{{if .Recipients}}\n"+
			"Уведомления получат: {{range $i, $nick := .Recipients}}{{if $i}}, {{end}}`{{$nick}}`{{end}}.{{end}}"),
	commentEdited: compileMessage[linkMessage]("commentEdited", "Комментарий [обновлён]({{.URL}})."),
	issueUnsubbed: compileMessage[issueMessage]("issueUnsubbed", "Вы успешно отписались от получения уведомлений по задаче '{{.Title}}'."),
	subscribed:    compileMessage[userMessage]("subscribed", "Вы подписаны на уведомления пользователя `{{.Username}}`."),
	userSettings:  compileMessage[userMessage]("userSettings", "Настройки подписки {{.Username}}"),
	notFoundPage:  "Not Found",
	help: compileMessage[[]telegram.BotCommand]("help", `{{range .}}/{{.Command}} — {{.Description}}
{{end}}`),
	helpDescription:        "получить справку",
	subscribeDescription:   "подписаться на уведомления",
	unsubscribeDescription: "отписаться от уведомлений",
	settingsDescription:    "изменение настроек подписки",
	commentEvent:           "Комментарий",
	pullReopenedEvent:      "PR переоткрыт",
	issueReopenedEvent:     "Задача переоткрыта",
	pullCloseEvent:         "Закрыт PR",
	issueCloseEvent:        "Закрыта задача",
	assignEvent:            "Назначен ответственный",
	reviewRequestedEvent:   "Запрос review",
	reviewDismissedEvent:   "Ваш review отклонён",
	reviewPostedEvent:      "Опубликован review",
	codeCommentEvent:       "Комментарий к коду",
	pullMergedEvent:        "PR слит",
	pullClosed:             "PR закрыт",
	issueClosed:            "Задача закрыта",
	newPull:                "Новый PR",
	newIssue:               "Новая задача",
	notification: compileMessage[notificationMessage]("notification",
		`{{if .HasComment}}💭{{else}}🔔{{end}} в <a href="{{.RepositoryURL}}">{{.Repository}}</a>{{if .Author}} от <a href="{{.AuthorURL}}">{{.Author}}</a>{{end}}
<b>{{.Event}}:</b> <a href="{{.IssueURL}}">#{{.IssueNumber}} «{{.IssueTitle}}»</a>{{if .HasComment}}

{{.Comment}}{{end}}`),
	fileAttachment:   compileMessage[attachmentMessage]("fileAttachment", "(файл ↓ №{{.Number}})"),
	imageAttachment:  compileMessage[attachmentMessage]("imageAttachment", "(изображение ↓ №{{.Number}})"),
	truncationMarker: "\n… (обрезано)",
}
