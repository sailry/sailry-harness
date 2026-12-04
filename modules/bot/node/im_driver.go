package botnode

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

// imDriver owns one external IM provider's transport loop and outbound message delivery.
type imDriver interface {
	Run(context.Context, *imConnection) error
	Send(context.Context, *imConnection, bot.ChannelConfig, bot.ChannelEffect) (string, error)
}

// imMessage is a normalized inbound IM message passed to the supervisor.
type imMessage struct {
	EventID        string
	MessageID      string
	SenderID       string
	Name           string
	AvatarURL      string
	Text           string
	ThreadID       string
	ReplyTo        string
	Mentioned      bool
	Direct         bool
	OpaqueSenderID bool
}

var errIMNotConnected = errors.New("channel has no authenticated connection")

type imConnection struct {
	Driver       string
	Config       map[string]string
	Bindings     []bot.ChannelConfig
	HTTPClient   *http.Client
	OnReceive    func(context.Context, string, imMessage) error
	onConnect    func()
	onDisconnect func()
	onBotName    func(string)
	readCursor   func() (string, error)
	saveCursor   func(string) error
}

func (c *imConnection) HasTarget(target string) bool {
	for _, binding := range c.Bindings {
		if binding.Target == "" || binding.Target == target {
			return true
		}
	}
	return false
}

func effectiveIMTarget(ch bot.ChannelConfig, eff bot.ChannelEffect) string {
	if ch.Target != "" {
		return ch.Target
	}
	return eff.Target
}

func (c *imConnection) Connected() {
	if c.onConnect != nil {
		c.onConnect()
	}
}

func (c *imConnection) Disconnected() {
	if c.onDisconnect != nil {
		c.onDisconnect()
	}
}

func (c *imConnection) SetBotName(name string) {
	if c.onBotName == nil {
		return
	}
	name = strings.TrimSpace(compactLine(name, 128))
	if name != "" {
		c.onBotName(name)
	}
}

func (c *imConnection) Receive(ctx context.Context, target string, msg imMessage) error {
	if c.OnReceive == nil {
		return errors.New("channel receiver is unavailable")
	}
	return c.OnReceive(ctx, target, msg)
}

func (c *imConnection) Cursor() (string, error) {
	if c.readCursor == nil {
		return "", nil
	}
	return c.readCursor()
}

func (c *imConnection) SaveCursor(value string) error {
	if c.saveCursor == nil {
		return nil
	}
	return c.saveCursor(value)
}

var imHTTPHosts = map[string][]string{
	"feishu":   {"open.feishu.cn"},
	"dingtalk": {"api.dingtalk.com"},
	"telegram": {"api.telegram.org"},
	"discord":  {"discord.com"},
	"slack":    {"slack.com"},
	"wecom":    {"qyapi.weixin.qq.com"},
	"weixin":   {".weixin.qq.com"},
}

func imEndpoint(rawURL, scheme string, allowed []string) bool {
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != scheme || u.User != nil || u.Fragment != "" || (u.Port() != "" && u.Port() != "443") {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, name := range allowed {
		if host == name || strings.HasPrefix(name, ".") && strings.HasSuffix(host, name) {
			return true
		}
	}
	return false
}

func (c *imConnection) JSON(ctx context.Context, method, address string, headers map[string]string, input, out any) error {
	if !imEndpoint(address, "https", imHTTPHosts[c.Driver]) {
		return errors.New("invalid channel API endpoint")
	}
	var body io.Reader
	if input != nil {
		b, err := json.Marshal(input)
		if err != nil {
			return errors.New("invalid channel request")
		}
		body = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, address, body)
	if err != nil {
		return errors.New("invalid channel request")
	}
	if input != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	client := http.Client{Timeout: 45 * time.Second}
	if c.HTTPClient != nil {
		client = *c.HTTPClient
	}
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := client.Do(req)
	if err != nil {
		return errors.New("channel API connection failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("channel API returned HTTP %d", resp.StatusCode)
	}
	if out == nil {
		return nil
	}
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(raw) > limit || json.Unmarshal(raw, out) != nil {
		return errors.New("invalid channel API response")
	}
	return nil
}

func imDeliveryText(effect bot.ChannelEffect) string {
	if effect.Event == "turn_reply" {
		return FormatIMPlainText(effect.Summary)
	}
	text := effect.Title
	if effect.Event != "" {
		text += " (" + effect.Event + ")"
	}
	if detail := strings.TrimSpace(effect.Detail); detail != "" {
		text += "\n" + detail
	} else if effect.Summary != "" {
		text += "\n" + effect.Summary
	}
	return FormatIMPlainText(text)
}

var (
	imDriversMu       sync.RWMutex
	imDriverFactories = map[string]func() imDriver{
		"weixin":   newWeixinDriver,
		"telegram": newTelegramDriver,
	}
)

func lookupIMDriver(name string) func() imDriver {
	imDriversMu.RLock()
	fn := imDriverFactories[name]
	imDriversMu.RUnlock()
	return fn
}
