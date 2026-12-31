package telegram

import (
	"context"
	"fmt"
	"log/slog"
	"regexp"
	"runtime/debug"
	"strings"
)

// Context passed to handlers.
type Context struct {
	Ctx           context.Context
	Update        Update
	Chat          *Chat
	From          *User
	Message       *Message
	CallbackQuery *CallbackQuery
	Match         []string
	Bot           *Bot
}

func (c *Context) requireChat() (*Chat, error) {
	if c.Chat == nil {
		return nil, fmt.Errorf("context has no chat")
	}
	return c.Chat, nil
}

func (c *Context) Reply(text string, extra *SendMessageExtra) (*Message, error) {
	chat, err := c.requireChat()
	if err != nil {
		return nil, err
	}
	return c.Bot.SendMessage(c.Ctx, chat.ID, text, extra)
}

func (c *Context) ReplyWithMarkdown(text string) (*Message, error) {
	chat, err := c.requireChat()
	if err != nil {
		return nil, err
	}
	return c.Bot.SendMessage(c.Ctx, chat.ID, text, &SendMessageExtra{ParseMode: "Markdown"})
}

func (c *Context) EditMessageText(text string, extra *EditMessageTextExtra) (*Message, error) {
	if c.CallbackQuery == nil || c.CallbackQuery.Message == nil {
		return nil, fmt.Errorf("context has no callback message to edit")
	}
	m := c.CallbackQuery.Message
	return c.Bot.EditMessageText(c.Ctx, m.Chat.ID, m.MessageID, text, extra)
}

func (c *Context) AnswerCbQuery(text ...string) error {
	if c.CallbackQuery == nil {
		return fmt.Errorf("context has no callback query to answer")
	}
	var t *string
	if len(text) > 0 {
		t = &text[0]
	}
	return c.Bot.AnswerCallbackQuery(c.Ctx, c.CallbackQuery.ID, t)
}

type MessageHandler func(*Context) error
type TextHandler func(*Context) error
type EditedMessageHandler func(*Context) error
type ActionHandler func(*Context) error
type ErrorHandler func(*Context, error)

type actionRegistration struct {
	pattern *regexp.Regexp
	handler ActionHandler
}

var reCommand = regexp.MustCompile(`^/([a-zA-Z0-9_]+)(?:@([a-zA-Z0-9_]+))?(?:\s|$)`)

func (b *Bot) Command(name string, handler MessageHandler) *Bot {
	b.commands[strings.ToLower(name)] = handler
	return b
}

func (b *Bot) Help(handler MessageHandler) *Bot {
	return b.Command("help", handler)
}

func (b *Bot) Start(handler MessageHandler) *Bot {
	return b.Command("start", handler)
}

func (b *Bot) Action(pattern string, handler ActionHandler) *Bot {
	b.actions = append(b.actions, actionRegistration{pattern: regexp.MustCompile(pattern), handler: handler})
	return b
}

func (b *Bot) OnText(handler TextHandler) *Bot {
	b.textHandlers = append(b.textHandlers, handler)
	return b
}

func (b *Bot) OnEditedMessage(handler EditedMessageHandler) *Bot {
	b.editedHandlers = append(b.editedHandlers, handler)
	return b
}

func (b *Bot) OnError(handler ErrorHandler) *Bot {
	b.errorHandler = handler
	return b
}

func (b *Bot) BeforeDispatch(handler func(*Context)) {
	b.beforeDispatch = handler
}

func (b *Bot) createContext(ctx context.Context, update Update) *Context {
	var chat *Chat
	var from *User
	switch {
	case update.CallbackQuery != nil:
		from = update.CallbackQuery.From
		if update.CallbackQuery.Message != nil {
			chat = &update.CallbackQuery.Message.Chat
		}
	case update.EditedMessage != nil:
		chat = &update.EditedMessage.Chat
		from = update.EditedMessage.From
	case update.Message != nil:
		chat = &update.Message.Chat
		from = update.Message.From
	}
	if ctx == nil {
		ctx = context.Background()
	}
	return &Context{
		Ctx:           ctx,
		Update:        update,
		Chat:          chat,
		From:          from,
		Message:       update.Message,
		CallbackQuery: update.CallbackQuery,
		Bot:           b,
	}
}

func (b *Bot) dispatch(c *Context) error {
	update := c.Update

	if update.CallbackQuery != nil {
		var data string
		if update.CallbackQuery.Data != nil {
			data = *update.CallbackQuery.Data
		}
		for _, act := range b.actions {
			if match := act.pattern.FindStringSubmatch(data); match != nil {
				c.Match = match
				return act.handler(c)
			}
		}
		return nil
	}

	if update.EditedMessage != nil {
		for _, handler := range b.editedHandlers {
			if err := handler(c); err != nil {
				return err
			}
		}
		return nil
	}

	if update.Message != nil {
		text := update.Message.Text
		if text != nil && strings.HasPrefix(*text, "/") {
			match := reCommand.FindStringSubmatch(*text)
			usernameOk := false
			if match != nil {
				usernameOk = match[2] == "" || b.BotInfo == nil || b.BotInfo.Username == "" ||
					strings.EqualFold(match[2], b.BotInfo.Username)
			}
			if match != nil && usernameOk {
				if handler, ok := b.commands[strings.ToLower(match[1])]; ok {
					return handler(c)
				}
			}
		}
		if text != nil {
			for _, handler := range b.textHandlers {
				if err := handler(c); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func (b *Bot) HandleUpdate(ctx context.Context, update Update) {
	c := b.createContext(ctx, update)
	err := func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				slog.Error("panic recovered in update handler", "panic", r, "stack", string(debug.Stack()))
				err = fmt.Errorf("panic: %v", r)
			}
		}()
		if b.beforeDispatch != nil {
			b.beforeDispatch(c)
		}
		return b.dispatch(c)
	}()
	if err != nil {
		if b.errorHandler != nil {
			b.errorHandler(c, err)
		} else {
			slog.Error("response handler failed", "error", err)
		}
	}
}
