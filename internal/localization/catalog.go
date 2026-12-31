// Package localization provides the bot's message catalogs.
package localization

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"text/template"

	"github.com/hg/gitea-telegram/internal/telegram"
)

// A catalog contains the user-facing copy for one language.
// Command names and callback payloads are independent of the language.
type Catalog struct {
	language                     string
	GiteaCodeEmpty               string
	InvalidChatID                string
	GiteaAuthFailed              string
	NoUsersToUnsub               string
	UnsubNotFound                string
	UnsubSuccess                 string
	UnsubFailed                  string
	ChooseUserToUnsub            string
	TokenCreationFailed          string
	StopwatchStopFailed          string
	StopwatchStartFailed         string
	UserNotFound                 string
	RequiredInfoNotFound         string
	RequestFailed                string
	IssueNotFound                string
	CommentRequirementsNotFound  string
	CommentDeleted               string
	CommentNotFound              string
	EmptyComment                 string
	NotFound                     string
	DeleteComment                string
	BeginIssue                   string
	StopIssue                    string
	UnsubIssue                   string
	NoSubscriptions              string
	ChooseSubscription           string
	TimeOffNotifications         string
	UnknownSetting               string
	SettingToggleFailed          string
	TimeOffNotificationsDisabled string
	TimeOffNotificationsEnabled  string
	NotFoundPage                 string
	HelpDescription              string
	SubscribeDescription         string
	UnsubscribeDescription       string
	SettingsDescription          string
	CommentEvent                 string
	PullReopenedEvent            string
	IssueReopenedEvent           string
	PullCloseEvent               string
	IssueCloseEvent              string
	AssignEvent                  string
	ReviewRequestedEvent         string
	ReviewDismissedEvent         string
	ReviewPostedEvent            string
	CodeCommentEvent             string
	PullMergedEvent              string
	PullClosed                   string
	IssueClosed                  string
	NewPull                      string
	NewIssue                     string
	TruncationMarker             string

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
	notification              messageTemplate[Notification]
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

// Notification is the data for a Telegram HTML notification. The caller
// escapes text and URL fields; Comment contains rendered Telegram HTML.
type Notification struct {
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

// Load selects a read-only catalog by language code. An empty code selects the default.
func Load(language string) (*Catalog, error) {
	language = strings.ToLower(strings.TrimSpace(language))
	if language == "" {
		language = "ru"
	}
	catalog := catalogs[language]
	if catalog == nil {
		return nil, fmt.Errorf("unsupported language %q", language)
	}
	return catalog, nil
}

var catalogs = map[string]*Catalog{"ru": &russian, "en": &english}

func Languages() []string { return slices.Sorted(maps.Keys(catalogs)) }

func (m *Catalog) Language() string { return m.language }

// ForProfile selects by the primary subtag of Telegram's IETF language code.
func ForProfile(code string, fallback *Catalog) *Catalog {
	language, _, _ := strings.Cut(strings.ToLower(strings.TrimSpace(code)), "-")
	if catalog := catalogs[language]; catalog != nil {
		return catalog
	}
	return fallback
}

func (m *Catalog) LoginOAuth(url string) string {
	return m.loginOAuth(linkMessage{URL: url})
}

func (m *Catalog) StopwatchStarted(title string) string {
	return m.stopwatchStarted(issueMessage{Title: title})
}

func (m *Catalog) StopwatchStopped(title string) string {
	return m.stopwatchStopped(issueMessage{Title: title})
}

func (m *Catalog) CommentUnexpectedResponse(url string) string {
	return m.commentUnexpectedResponse(linkMessage{URL: url})
}

func (m *Catalog) CommentSaved(url string, recipients []string) string {
	return m.commentSaved(postedCommentMessage{URL: url, Recipients: recipients})
}

func (m *Catalog) CommentEdited(url string) string {
	return m.commentEdited(linkMessage{URL: url})
}

func (m *Catalog) IssueUnsubbed(title string) string {
	return m.issueUnsubbed(issueMessage{Title: title})
}

func (m *Catalog) Subscribed(username string) string {
	return m.subscribed(userMessage{Username: username})
}

func (m *Catalog) UserSettings(username string) string {
	return m.userSettings(userMessage{Username: username})
}

func (m *Catalog) Help(commands []telegram.BotCommand) string {
	return m.help(commands)
}

func (m *Catalog) Notification(data Notification) string {
	return m.notification(data)
}

func (m *Catalog) Attachment(number int, image bool) string {
	data := attachmentMessage{Number: number}
	if image {
		return m.imageAttachment(data)
	}
	return m.fileAttachment(data)
}
