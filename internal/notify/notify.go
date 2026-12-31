// Package notify sends Telegram notifications: the daily digest of the
// newest archived videos and the archive size warning. Message content and
// deduplication decisions are pure functions (digest.go); Sender only
// delivers text through the Telegram Bot API.
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/exiguus/detube/internal/config"
)

const (
	defaultAPIBase   = "https://api.telegram.org"
	requestTimeout   = 10 * time.Second
	maxResponseBytes = 64 * 1024
	// maxMessageRunes caps a message below the Telegram limit of 4096
	// characters.
	maxMessageRunes = 4000

	contentTypeJSON  = "application/json"
	parseModeHTML    = "HTML"
	telegramBotPath  = "/bot"
	telegramSendPath = "/sendMessage"
)

// Sender sends messages through the Telegram Bot API.
type Sender struct {
	token   string
	chatID  string
	apiBase string
	logger  *slog.Logger
	client  *http.Client
}

// sendMessageRequest is the JSON body accepted by Telegram sendMessage.
type sendMessageRequest struct {
	ChatID                string `json:"chat_id"`
	Text                  string `json:"text"`
	ParseMode             string `json:"parse_mode"`
	DisableWebPagePreview bool   `json:"disable_web_page_preview"`
}

// telegramResponse is the subset of the Telegram response used by Sender.
type telegramResponse struct {
	OK          bool   `json:"ok"`
	Description string `json:"description"`
}

// NewSender returns a Sender using the public Telegram API.
func NewSender(cfg config.NotifyConfig, logger *slog.Logger) *Sender {
	return NewSenderWithAPI(cfg, logger, defaultAPIBase)
}

// NewSenderWithAPI returns a Sender with a custom API base URL (used in
// tests). An empty apiBase falls back to the public Telegram API.
func NewSenderWithAPI(cfg config.NotifyConfig, logger *slog.Logger, apiBase string) *Sender {
	if apiBase == "" {
		apiBase = defaultAPIBase
	}
	return &Sender{
		token:   cfg.Token,
		chatID:  cfg.ChatID,
		apiBase: strings.TrimRight(apiBase, "/"),
		logger:  logger,
		client: &http.Client{
			Transport:     nil,
			CheckRedirect: nil,
			Jar:           nil,
			Timeout:       requestTimeout,
		},
	}
}

// Configured reports whether a bot token and a chat ID are set.
func (s *Sender) Configured() bool {
	return s.token != "" && s.chatID != ""
}

// Send delivers one message (HTML parse mode, link previews disabled).
// Overlong messages are truncated below the Telegram limit. The bot token
// travels in the request URL and is never logged.
func (s *Sender) Send(ctx context.Context, text string) error {
	if !s.Configured() {
		return errors.New("telegram not configured: set TELEGRAM_TOKEN and TELEGRAM_CHAT_ID")
	}
	runes := []rune(text)
	if len(runes) > maxMessageRunes {
		text = string(runes[:maxMessageRunes]) + "…"
	}
	body, err := json.Marshal(sendMessageRequest{
		ChatID:                s.chatID,
		Text:                  text,
		ParseMode:             parseModeHTML,
		DisableWebPagePreview: true,
	})
	if err != nil {
		return fmt.Errorf("marshal telegram request: %w", err)
	}
	url := s.apiBase + telegramBotPath + s.token + telegramSendPath
	req, rerr := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(body))
	if rerr != nil {
		return fmt.Errorf("build telegram request: %w", rerr)
	}
	req.Header.Set("Content-Type", contentTypeJSON)
	resp, derr := s.client.Do(req)
	if derr != nil {
		return fmt.Errorf("send telegram message: %w", derr)
	}
	defer func() { _ = resp.Body.Close() }()
	data, rerr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if rerr != nil {
		return fmt.Errorf("read telegram response: %w", rerr)
	}
	var result telegramResponse
	if uerr := json.Unmarshal(data, &result); uerr != nil {
		return fmt.Errorf("parse telegram response: %w", uerr)
	}
	if resp.StatusCode != http.StatusOK || !result.OK {
		return fmt.Errorf("telegram sendMessage failed: status %d: %s", resp.StatusCode, result.Description)
	}
	if s.logger != nil {
		s.logger.DebugContext(ctx, "telegram message sent", slog.Int("chars", len(runes)))
	}
	return nil
}
