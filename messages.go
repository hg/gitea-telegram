package main

import (
	"fmt"
	"strings"
	"text/template"

	"github.com/hg/gitea-telegram/internal/telegram"
)

// A catalog contains the user-facing copy for one deployment language.
// Command names and callback payloads are independent of the language.
type messageCatalog struct {
	giteaCodeEmpty               string
	invalidChatID                string
	giteaAuthFailed              string
	noUsersToUnsub               string
	unsubNotFound                string
	unsubSuccess                 string
	unsubFailed                  string
	chooseUserToUnsub            string
	tokenCreationFailed          string
	stopwatchStopFailed          string
	stopwatchStartFailed         string
	userNotFound                 string
	requiredInfoNotFound         string
	requestFailed                string
	issueNotFound                string
	commentRequirementsNotFound  string
	commentDeleted               string
	commentNotFound              string
	emptyComment                 string
	notFound                     string
	deleteComment                string
	beginIssue                   string
	stopIssue                    string
	unsubIssue                   string
	noSubscriptions              string
	chooseSubscription           string
	timeOffNotifications         string
	unknownSetting               string
	settingToggleFailed          string
	timeOffNotificationsDisabled string
	timeOffNotificationsEnabled  string
	notFoundPage                 string
	helpDescription              string
	subscribeDescription         string
	unsubscribeDescription       string
	settingsDescription          string
	commentEvent                 string
	pullReopenedEvent            string
	issueReopenedEvent           string
	pullCloseEvent               string
	issueCloseEvent              string
	assignEvent                  string
	reviewRequestedEvent         string
	reviewDismissedEvent         string
	reviewPostedEvent            string
	codeCommentEvent             string
	pullMergedEvent              string
	pullClosed                   string
	issueClosed                  string
	newPull                      string
	newIssue                     string
	truncationMarker             string

	loginOAuth                messageTemplate[linkMessage]
	stopwatchStarted          messageTemplate[issueMessage]
	stopwatchStopped          messageTemplate[issueMessage]
	commentUnexpectedResponse messageTemplate[linkMessage]
	commentSaved              messageTemplate[postedCommentMessage]
	commentEdited             messageTemplate[linkMessage]
	issueUnsubbed             messageTemplate[issueMessage]
	subscribed                messageTemplate[userMessage]
	userSettings              messageTemplate[userMessage]
	help                      messageTemplate[[]telegram.BotCommand]
	notification              messageTemplate[notificationMessage]
	fileAttachment            messageTemplate[attachmentMessage]
	imageAttachment           messageTemplate[attachmentMessage]
}

type linkMessage struct{ URL string }
type issueMessage struct{ Title string }
type userMessage struct{ Username string }
type attachmentMessage struct{ Number int }

type postedCommentMessage struct {
	URL        string
	Recipients []string
}

// A notification template is Telegram HTML. The formatter escapes text and URL
// fields before rendering; Comment contains already-rendered Telegram HTML.
type notificationMessage struct {
	Repository    string
	RepositoryURL string
	Author        string
	AuthorURL     string
	IssueTitle    string
	IssueURL      string
	IssueNumber   int64
	Event         string
	Comment       string
	HasComment    bool
}

// Catalogs define complete messages with named fields, so translations can
// reorder or conditionally render any part. Catalog templates are trusted code.
type messageTemplate[T any] func(T) string

func compileMessage[T any](name, body string) messageTemplate[T] {
	tmpl := template.Must(template.New(name).Parse(body))
	return func(data T) string {
		var out strings.Builder
		if err := tmpl.Execute(&out, data); err != nil {
			panic(fmt.Errorf("render message %s: %w", name, err))
		}
		return out.String()
	}
}

func loadMessages(language string) (*messageCatalog, error) {
	switch strings.ToLower(strings.TrimSpace(language)) {
	case "", "ru":
		return &russian, nil
	default:
		return nil, fmt.Errorf("BOT_LANGUAGE: unsupported language %q", language)
	}
}

func (m *messageCatalog) commands() []telegram.BotCommand {
	return []telegram.BotCommand{
		{Command: "/" + cmdHelp, Description: m.helpDescription},
		{Command: "/" + cmdSubscribe, Description: m.subscribeDescription},
		{Command: "/" + cmdUnsubscribe, Description: m.unsubscribeDescription},
		{Command: "/" + cmdSettings, Description: m.settingsDescription},
	}
}
