package bot

import (
	"strings"

	"github.com/hg/gitea-telegram/internal/localization"
	"github.com/hg/gitea-telegram/internal/telegram"
)

func isPrivateSender(c *telegram.Context) bool {
	return c.Chat != nil && c.Chat.Type == "private" && c.From != nil && c.Chat.ID == c.From.ID
}

func (a *Bot) rememberLanguage(c *telegram.Context) {
	if !isPrivateSender(c) {
		return
	}
	language := strings.TrimSpace(c.From.LanguageCode)
	if language == "" {
		return
	}
	messages := localization.ForProfile(language, a.cfg.Messages)
	a.languagesMu.Lock()
	defer a.languagesMu.Unlock()
	if messages == a.cfg.Messages {
		delete(a.chatLanguages, c.Chat.ID)
	} else {
		a.chatLanguages[c.Chat.ID] = messages
	}
}

func (a *Bot) messages(c *telegram.Context) *localization.Catalog {
	if c.From != nil && strings.TrimSpace(c.From.LanguageCode) != "" {
		return localization.ForProfile(c.From.LanguageCode, a.cfg.Messages)
	}
	if c.Chat != nil && c.Chat.Type == "private" {
		return a.ChatMessages(c.Chat.ID)
	}
	return a.cfg.Messages
}

// ChatMessages uses the last observed private-chat profile language for
// operations such as OAuth sign-up that have no Telegram update attached.
func (a *Bot) ChatMessages(chatID int64) *localization.Catalog {
	a.languagesMu.RLock()
	messages := a.chatLanguages[chatID]
	a.languagesMu.RUnlock()
	if messages == nil {
		return a.cfg.Messages
	}
	return messages
}
