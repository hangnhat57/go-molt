// Package channels provides channel adapter implementations
package channels

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"

	tgbotapi "github.com/go-telegram-bot-api/telegram-bot-api/v5"
	"github.com/hangnhat57/go-molt/internal/config"
	"github.com/hangnhat57/go-molt/internal/gateway"
)

// TelegramChannel implements the Channel interface for Telegram
type TelegramChannel struct {
	bot        *tgbotapi.BotAPI
	cfg        *config.TelegramConfig
	msgHandler func(*gateway.ChannelMessage)
	logger     *slog.Logger
	ctx        context.Context
	cancel     context.CancelFunc
}

// NewTelegramChannel creates a new Telegram channel adapter
func NewTelegramChannel(cfg *config.TelegramConfig) (*TelegramChannel, error) {
	if cfg.BotToken == "" {
		return nil, fmt.Errorf("telegram bot token is required")
	}

	bot, err := tgbotapi.NewBotAPI(cfg.BotToken)
	if err != nil {
		return nil, fmt.Errorf("failed to create telegram bot: %w", err)
	}

	return &TelegramChannel{
		bot:    bot,
		cfg:    cfg,
		logger: slog.Default().With("channel", "telegram"),
	}, nil
}

// ID returns the channel identifier
func (c *TelegramChannel) ID() string {
	return "telegram"
}

// Name returns the channel name
func (c *TelegramChannel) Name() string {
	return "Telegram"
}

// Start starts the Telegram bot
func (c *TelegramChannel) Start(ctx context.Context) error {
	c.ctx, c.cancel = context.WithCancel(ctx)

	u := tgbotapi.NewUpdate(0)
	u.Timeout = 60

	updates := c.bot.GetUpdatesChan(u)

	c.logger.Info("Telegram bot started", "username", c.bot.Self.UserName)

	go func() {
		for {
			select {
			case <-c.ctx.Done():
				return
			case update := <-updates:
				c.handleUpdate(update)
			}
		}
	}()

	return nil
}

// Stop stops the Telegram bot
func (c *TelegramChannel) Stop() error {
	if c.cancel != nil {
		c.cancel()
	}
	c.bot.StopReceivingUpdates()
	return nil
}

// Send sends a message through Telegram
func (c *TelegramChannel) Send(msg *gateway.OutgoingMessage) error {
	chatID, err := strconv.ParseInt(msg.ChatID, 10, 64)
	if err != nil {
		return fmt.Errorf("invalid chat ID: %w", err)
	}

	tgMsg := tgbotapi.NewMessage(chatID, msg.Text)

	if msg.ParseMode == "markdown" {
		tgMsg.ParseMode = tgbotapi.ModeMarkdown
	} else if msg.ParseMode == "html" {
		tgMsg.ParseMode = tgbotapi.ModeHTML
	}

	if msg.ReplyTo != "" {
		replyID, err := strconv.Atoi(msg.ReplyTo)
		if err == nil {
			tgMsg.ReplyToMessageID = replyID
		}
	}

	_, err = c.bot.Send(tgMsg)
	return err
}

// SetMessageHandler sets the handler for incoming messages
func (c *TelegramChannel) SetMessageHandler(handler func(*gateway.ChannelMessage)) {
	c.msgHandler = handler
}

// Status returns the channel status
func (c *TelegramChannel) Status() gateway.ChannelStatus {
	return gateway.ChannelStatus{
		ID:        c.ID(),
		Name:      c.Name(),
		Connected: c.bot != nil,
	}
}

func (c *TelegramChannel) handleUpdate(update tgbotapi.Update) {
	if update.Message == nil {
		return
	}

	msg := update.Message

	// Check allowlist if configured
	if len(c.cfg.Allowlist) > 0 {
		allowed := false
		for _, id := range c.cfg.Allowlist {
			if msg.From.ID == id {
				allowed = true
				break
			}
		}
		if !allowed {
			c.logger.Debug("Ignored message from non-allowlisted user",
				"userId", msg.From.ID,
				"username", msg.From.UserName,
			)
			return
		}
	}

	if c.msgHandler == nil {
		return
	}

	channelMsg := &gateway.ChannelMessage{
		Channel:   c.ID(),
		ChatID:    strconv.FormatInt(msg.Chat.ID, 10),
		MessageID: strconv.Itoa(msg.MessageID),
		From:      msg.From.FirstName + " " + msg.From.LastName,
		FromID:    strconv.FormatInt(msg.From.ID, 10),
		Text:      msg.Text,
		Metadata: map[string]interface{}{
			"username": msg.From.UserName,
			"chatType": msg.Chat.Type,
		},
	}

	// Handle media
	if msg.Photo != nil && len(msg.Photo) > 0 {
		// Get highest resolution photo
		photo := msg.Photo[len(msg.Photo)-1]
		channelMsg.Media = append(channelMsg.Media, gateway.MediaAttachment{
			Type: "image",
			URL:  photo.FileID,
		})
		if channelMsg.Text == "" {
			channelMsg.Text = msg.Caption
		}
	}

	if msg.Document != nil {
		channelMsg.Media = append(channelMsg.Media, gateway.MediaAttachment{
			Type:     "document",
			URL:      msg.Document.FileID,
			MimeType: msg.Document.MimeType,
			Size:     int64(msg.Document.FileSize),
		})
	}

	if msg.Voice != nil {
		channelMsg.Media = append(channelMsg.Media, gateway.MediaAttachment{
			Type:     "audio",
			URL:      msg.Voice.FileID,
			MimeType: msg.Voice.MimeType,
		})
	}

	// Handle reply
	if msg.ReplyToMessage != nil {
		channelMsg.ReplyTo = strconv.Itoa(msg.ReplyToMessage.MessageID)
	}

	c.msgHandler(channelMsg)
}
