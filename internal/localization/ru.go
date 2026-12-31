package localization

import "github.com/hg/gitea-telegram/internal/telegram"

var russian = Catalog{
	language:                     "ru",
	GiteaCodeEmpty:               "Разрешите приложению доступ к своему аккаунту.",
	InvalidChatID:                "Получен некорректный ответ.\nПопробуйте ещё раз.",
	GiteaAuthFailed:              "Не удалось завершить аутентификацию в Gitea.",
	NoUsersToUnsub:               "Вы не подписаны ни на одного пользователя.",
	UnsubNotFound:                "Пользоатель не найден.\nВозможно, вы уже отписывались.",
	UnsubSuccess:                 "Вы успешно отписались от оповещений.",
	UnsubFailed:                  "Не удалось отписаться от оповещений.\nПопробуйте ещё раз позже.",
	ChooseUserToUnsub:            "Выберите пользователя, от которого желаете отписаться.",
	TokenCreationFailed:          "Не удалось создать токен.",
	StopwatchStopFailed:          "Не удалось остановить выполнение задачи.",
	StopwatchStartFailed:         "Не удалось начать выполнение задачи.",
	UserNotFound:                 "Пользователь не найден.",
	RequiredInfoNotFound:         "Не удалось найти необходимые сведения в базе данных.",
	RequestFailed:                "Не удалось обработать запрос.",
	IssueNotFound:                "Задача не найдена.",
	CommentRequirementsNotFound:  "На это сообщение нельзя ответить.",
	CommentDeleted:               "Комментарий удалён.",
	CommentNotFound:              "Комментарий не найден.\nВозможно, он был удалён.",
	EmptyComment:                 "Вы отправили пустое сообщение.",
	NotFound:                     "Вы не выбрали сообщение, на которое желаете ответить.",
	DeleteComment:                "Удалить комментарий",
	BeginIssue:                   "Начать таймер",
	StopIssue:                    "Остановить таймер",
	UnsubIssue:                   "Отписаться",
	NoSubscriptions:              "У вас нет подписок на уведомления.",
	ChooseSubscription:           "Выберите подписку.",
	TimeOffNotifications:         "Уведомления в нерабочее время",
	UnknownSetting:               "Неизвестная настройка.",
	SettingToggleFailed:          "Не удалось изменить настройку.",
	TimeOffNotificationsDisabled: "Вы больше не будете получать уведомления в нерабочее время.",
	TimeOffNotificationsEnabled:  "Вы подписались на получение уведомлений в нерабочее время.",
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
	NotFoundPage:  "Not Found",
	help: compileMessage[[]telegram.BotCommand]("help", `{{range .}}/{{.Command}} — {{.Description}}
{{end}}`),
	HelpDescription:        "получить справку",
	SubscribeDescription:   "подписаться на уведомления",
	UnsubscribeDescription: "отписаться от уведомлений",
	SettingsDescription:    "изменение настроек подписки",
	CommentEvent:           "Комментарий",
	PullReopenedEvent:      "PR переоткрыт",
	IssueReopenedEvent:     "Задача переоткрыта",
	PullCloseEvent:         "Закрыт PR",
	IssueCloseEvent:        "Закрыта задача",
	AssignEvent:            "Назначен ответственный",
	ReviewRequestedEvent:   "Запрос review",
	ReviewDismissedEvent:   "Ваш review отклонён",
	ReviewPostedEvent:      "Опубликован review",
	CodeCommentEvent:       "Комментарий к коду",
	PullMergedEvent:        "PR слит",
	PullClosed:             "PR закрыт",
	IssueClosed:            "Задача закрыта",
	NewPull:                "Новый PR",
	NewIssue:               "Новая задача",
	notification: compileMessage[Notification]("notification",
		`{{if .HasComment}}💭{{else}}🔔{{end}} в <a href="{{.RepositoryURL}}">{{.Repository}}</a>{{if .Author}} от <a href="{{.AuthorURL}}">{{.Author}}</a>{{end}}
<b>{{.Event}}:</b> <a href="{{.IssueURL}}">#{{.IssueNumber}} «{{.IssueTitle}}»</a>{{if .HasComment}}

{{.Comment}}{{end}}`),
	fileAttachment:   compileMessage[attachmentMessage]("fileAttachment", "(файл ↓ №{{.Number}})"),
	imageAttachment:  compileMessage[attachmentMessage]("imageAttachment", "(изображение ↓ №{{.Number}})"),
	TruncationMarker: "\n… (обрезано)",
}
