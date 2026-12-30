package main

import (
	"fmt"
	"strings"
)

// User-visible strings (leading/trailing newlines are significant).

const msgGiteaCodeEmpty = `
Разрешите приложению доступ к своему аккаунту.
`

const msgInvalidChatId = `
Получен некорректный ответ.
Попробуйте ещё раз.
`

const msgGiteaAuthFailed = `
Не удалось завершить аутентификацию в Gitea.
`

const msgNoUsersToUnsub = `
Вы не подписаны ни на одного пользователя.
`

const msgUnsubNotFound = `
Пользоатель не найден.
Возможно, вы уже отписывались.
`

const msgUnsubSuccess = `
Вы успешно отписались от оповещений.
`

const msgUnsubFailed = `
Не удалось отписаться от оповещений.
Попробуйте ещё раз позже.
`

const msgChooseUserToUnsub = `
Выберите пользователя, от которого желаете отписаться.
`

const msgTokenCreationFailed = `
Не удалось создать токен.
`

func msgLoginOauth(chatID int64, startURL string) string {
	return fmt.Sprintf(`
Чтобы подписаться на уведомления, перейдите на [эту страницу](%s/%d).
Вы будете перенаправлены в Gitea.
Разрешите боту доступ к своему аккаунту, нажав красную кнопку.
Не закрывайте страницу в браузере, пока бот не оповестит вас о завершении подписки.
`, startURL, chatID)
}

func msgStopwatchStarted(name string) string {
	return `
Вы начали выполнение задачи '` + name + `'.
`
}

func msgStopwatchStopped(name string) string {
	return `
Вы остановили выполнение задачи '` + name + `'.
`
}

const msgStopwatchStopFailed = `
Не удалось остановить выполнение задачи.
`

const msgStopwatchStartFailed = `
Не удалось начать выполнение задачи.
`

const msgUserNotFound = `
Пользователь не найден.
`

const msgRequiredInfoNotFound = `
Не удалось найти необходимые сведения в базе данных.
`

const msgSubscriptionFailed = `
Не удалось подписаться на уведомления пользователя.
`

const msgRequestFailed = `
Не удалось обработать запрос.
`

const msgIssueNotFound = `
Задача не найдена.
`

func msgCommentUnexpectedResponse(url string) string {
	return `
Сервер вернул неожиданный ответ.
Возможно, комментарий был сохранён.
Проверьте самостоятельно [через браузер](` + url + `).
`
}

func msgCommentSaved(url string, nicks []string) string {
	msg := "Комментарий [опубликован](" + url + ").\nЕго можно изменить, отредактировав ваше сообщение выше."
	if len(nicks) > 0 {
		quoted := make([]string, len(nicks))
		for i, n := range nicks {
			quoted[i] = "`" + n + "`"
		}
		return msg + "\nУведомления получат: " + strings.Join(quoted, ", ") + "."
	}
	return msg
}

func msgCommentEdited(url string) string {
	return `
Комментарий [обновлён](` + url + `).
`
}

const msgCommentRequirementsNotFound = `
На это сообщение нельзя ответить.
`

const msgCommentDeleted = `
Комментарий удалён.
`

const msgCommentNotFound = `
Комментарий не найден.
Возможно, он был удалён.
`

const msgEmptyComment = `
Вы отправили пустое сообщение.
`

const msgNotFound = `
Вы не выбрали сообщение, на которое желаете ответить.
`

func msgIssueUnsubbed(name string) string {
	return `
Вы успешно отписались от получения уведомлений по задаче '` + name + `'.
`
}

func msgSubscribed(username string) string {
	return "\nВы подписаны на уведомления пользователя `" + username + "`.\n"
}

const msgDeleteComment = `
Удалить комментарий
`

const msgBeginIssue = `
Начать таймер
`

const msgStopIssue = `
Остановить таймер
`

const msgUnsubIssue = `
Отписаться
`

const msgNoSubscriptions = `
У вас нет подписок на уведомления.
`

const msgChooseSubscription = `
Выберите подписку.
`

func msgUserSettings(name string) string {
	return `
Настройки подписки ` + name + `
`
}

const msgTimeOffNotifications = `
Уведомления в нерабочее время
`

const msgUnknownSetting = `
Неизвестная настройка.
`

const msgSettingToggleFailed = `
Не удалось изменить настройку.
`

const msgTimeOffNotificationsDisabled = `
Вы больше не будете получать уведомления в нерабочее время.
`

const msgTimeOffNotificationsEnabled = `
Вы подписались на получение уведомлений в нерабочее время.
`
