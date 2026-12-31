package main

import (
	"fmt"
	"strings"

	"github.com/hg/gitea-telegram/internal/telegram"
)

// A catalog contains the user-facing copy for one deployment language.
// Command names and callback payloads are independent of the language.
type messageCatalog struct {
	giteaCodeEmpty                  string
	invalidChatID                   string
	giteaAuthFailed                 string
	noUsersToUnsub                  string
	unsubNotFound                   string
	unsubSuccess                    string
	unsubFailed                     string
	chooseUserToUnsub               string
	tokenCreationFailed             string
	stopwatchStopFailed             string
	stopwatchStartFailed            string
	userNotFound                    string
	requiredInfoNotFound            string
	requestFailed                   string
	issueNotFound                   string
	commentRequirementsNotFound     string
	commentDeleted                  string
	commentNotFound                 string
	emptyComment                    string
	notFound                        string
	deleteComment                   string
	beginIssue                      string
	stopIssue                       string
	unsubIssue                      string
	noSubscriptions                 string
	chooseSubscription              string
	timeOffNotifications            string
	unknownSetting                  string
	settingToggleFailed             string
	timeOffNotificationsDisabled    string
	timeOffNotificationsEnabled     string
	loginOAuthFormat                string
	stopwatchStartedFormat          string
	stopwatchStoppedFormat          string
	commentUnexpectedResponseFormat string
	commentSavedFormat              string
	commentReceiversFormat          string
	commentEditedFormat             string
	issueUnsubbedFormat             string
	subscribedFormat                string
	userSettingsFormat              string
	notFoundPage                    string
	helpCommandFormat               string
	helpDescription                 string
	subscribeDescription            string
	unsubscribeDescription          string
	settingsDescription             string
	commentEvent                    string
	pullReopenedEvent               string
	issueReopenedEvent              string
	pullCloseEvent                  string
	issueCloseEvent                 string
	assignEvent                     string
	reviewRequestedEvent            string
	reviewDismissedEvent            string
	reviewPostedEvent               string
	codeCommentEvent                string
	pullMergedEvent                 string
	pullClosed                      string
	issueClosed                     string
	newPull                         string
	newIssue                        string
	notificationAuthorFormat        string
	notificationIssueFormat         string
	notificationHeaderFormat        string
	fileAttachmentFormat            string
	imageAttachmentFormat           string
	truncationMarker                string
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

func (m *messageCatalog) commentSaved(url string, nicks []string) string {
	text := fmt.Sprintf(m.commentSavedFormat, url)
	if len(nicks) == 0 {
		return text
	}
	quoted := make([]string, len(nicks))
	for i, nick := range nicks {
		quoted[i] = "`" + nick + "`"
	}
	return text + fmt.Sprintf(m.commentReceiversFormat, strings.Join(quoted, ", "))
}
