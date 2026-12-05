package botnode

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	bot "github.com/sailry/sailry-harness/modules/bot/service"
)

const (
	defaultWeixinBaseURL   = "https://ilinkai.weixin.qq.com"
	weixinChannelVersion   = "1.0.3"
	weixinAppID            = "bot"
	weixinAppClientVersion = "65536"
	weixinMaxContextTokens = 64
)

type weixinDriver struct {
	mu        sync.Mutex
	ctxTokens map[string]string
	ctxOrder  []string
}

func newWeixinDriver() imDriver { return &weixinDriver{} }

type weixinCursor struct {
	Buf       string            `json:"buf,omitempty"`
	CtxTokens map[string]string `json:"ctx_tokens,omitempty"`
}

type weixinBaseInfo struct {
	ChannelVersion string `json:"channel_version"`
}

type weixinTextItem struct {
	Text string `json:"text"`
}

type weixinMsgItem struct {
	Type     int             `json:"type"`
	TextItem *weixinTextItem `json:"text_item,omitempty"`
}

type weixinIncomingMsg struct {
	Seq          int64           `json:"seq"`
	MessageID    int64           `json:"message_id"`
	FromUserID   string          `json:"from_user_id"`
	ToUserID     string          `json:"to_user_id"`
	CreateTimeMs int64           `json:"create_time_ms"`
	MessageType  int             `json:"message_type"`
	ContextToken string          `json:"context_token"`
	ItemList     []weixinMsgItem `json:"item_list"`
}

func weixinBaseURL(raw string) (string, error) {
	u := strings.TrimRight(strings.TrimSpace(raw), "/")
	if u == "" {
		u = defaultWeixinBaseURL
	}
	if !imEndpoint(u, "https", imHTTPHosts["weixin"]) {
		return "", errors.New("invalid WeChat ClawBot API endpoint")
	}
	return u, nil
}

func weixinUIN() string {
	var b [4]byte
	_, _ = rand.Read(b[:])
	n := binary.BigEndian.Uint32(b[:])
	return base64.StdEncoding.EncodeToString([]byte(strconv.FormatUint(uint64(n), 10)))
}

func weixinHeaders(token string) map[string]string {
	h := map[string]string{
		"Content-Type":            "application/json",
		"AuthorizationType":       "ilink_bot_token",
		"X-WECHAT-UIN":            weixinUIN(),
		"iLink-App-Id":            weixinAppID,
		"iLink-App-ClientVersion": weixinAppClientVersion,
	}
	if token != "" {
		h["Authorization"] = "Bearer " + token
	}
	return h
}

func weixinHTTPGet(ctx context.Context, client *http.Client, endpoint string, out any) error {
	if !imEndpoint(endpoint, "https", imHTTPHosts["weixin"]) {
		return errors.New("invalid WeChat ClawBot API endpoint")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return errors.New("invalid WeChat ClawBot request")
	}
	for k, v := range weixinHeaders("") {
		req.Header.Set(k, v)
	}
	hc := http.Client{Timeout: 40 * time.Second}
	if client != nil {
		hc = *client
	}
	hc.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := hc.Do(req)
	if err != nil {
		return errors.New("WeChat ClawBot connection failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("WeChat ClawBot API returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return errors.New("failed to read WeChat ClawBot response")
	}
	if err := json.Unmarshal(data, out); err != nil {
		return errors.New("invalid WeChat ClawBot response")
	}
	return nil
}

func startWeixinQRLogin(ctx context.Context, client *http.Client) (string, string, error) {
	var resp struct {
		QRCode           string `json:"qrcode"`
		QRCodeImgContent string `json:"qrcode_img_content"`
	}
	endpoint := defaultWeixinBaseURL + "/ilink/bot/get_bot_qrcode?bot_type=3"
	if err := weixinHTTPGet(ctx, client, endpoint, &resp); err != nil {
		return "", "", err
	}
	qrToken := strings.TrimSpace(resp.QRCode)
	qrURL := strings.TrimSpace(resp.QRCodeImgContent)
	if qrToken == "" || qrURL == "" {
		return "", "", errors.New("WeChat ClawBot did not return a QR code")
	}
	return qrToken, qrURL, nil
}

func pollWeixinQRStatus(ctx context.Context, client *http.Client, qrToken string) (string, map[string]string, error) {
	var resp struct {
		Status      string `json:"status"`
		BotToken    string `json:"bot_token"`
		ILinkBotID  string `json:"ilink_bot_id"`
		ILinkUserID string `json:"ilink_user_id"`
		BaseURL     string `json:"baseurl"`
	}
	endpoint := defaultWeixinBaseURL + "/ilink/bot/get_qrcode_status?qrcode=" + url.QueryEscape(qrToken)
	if err := weixinHTTPGet(ctx, client, endpoint, &resp); err != nil {
		return "", nil, err
	}
	status := strings.TrimSpace(resp.Status)
	if status == "" {
		status = "wait"
	}
	if status != "confirmed" {
		return status, nil, nil
	}
	token := strings.TrimSpace(resp.BotToken)
	if token == "" {
		return "", nil, errors.New("WeChat ClawBot confirmation did not include a bot token")
	}
	base, err := weixinBaseURL(resp.BaseURL)
	if err != nil {
		return "", nil, err
	}
	cfg := map[string]string{
		"bot_token": token,
		"base_url":  base,
	}
	if botID := strings.TrimSpace(resp.ILinkBotID); botID != "" {
		cfg["bot_id"] = botID
	}
	if userID := strings.TrimSpace(resp.ILinkUserID); userID != "" {
		cfg["owner_external_id"] = userID
	}
	return status, cfg, nil
}

func (d *weixinDriver) rememberContextToken(userID, token string) {
	if userID == "" || token == "" {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.ctxTokens == nil {
		d.ctxTokens = make(map[string]string)
	}
	if _, exists := d.ctxTokens[userID]; !exists {
		d.ctxOrder = append(d.ctxOrder, userID)
		if len(d.ctxOrder) > weixinMaxContextTokens {
			evict := d.ctxOrder[0]
			d.ctxOrder = d.ctxOrder[1:]
			delete(d.ctxTokens, evict)
		}
	}
	d.ctxTokens[userID] = token
}

func (d *weixinDriver) contextToken(userID string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.ctxTokens[userID]
}

func (d *weixinDriver) Run(ctx context.Context, c *imConnection) error {
	base, err := weixinBaseURL(c.Config["base_url"])
	if err != nil {
		return err
	}
	token := strings.TrimSpace(c.Config["bot_token"])
	if token == "" {
		return errIMNotConnected
	}
	var cursor weixinCursor
	if raw, err := c.Cursor(); err == nil && raw != "" {
		_ = json.Unmarshal([]byte(raw), &cursor)
		for uid, tok := range cursor.CtxTokens {
			d.rememberContextToken(uid, tok)
		}
	}
	c.Connected()
	for ctx.Err() == nil {
		body := map[string]any{
			"get_updates_buf": cursor.Buf,
			"base_info":       weixinBaseInfo{ChannelVersion: weixinChannelVersion},
		}
		var resp struct {
			Ret           int                 `json:"ret"`
			GetUpdatesBuf string              `json:"get_updates_buf"`
			Msgs          []weixinIncomingMsg `json:"msgs"`
		}
		if err := c.JSON(ctx, http.MethodPost, base+"/ilink/bot/getupdates", weixinHeaders(token), body, &resp); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		if resp.GetUpdatesBuf != "" {
			cursor.Buf = resp.GetUpdatesBuf
		}
		for _, m := range resp.Msgs {
			if m.MessageType != 1 || strings.TrimSpace(m.FromUserID) == "" {
				continue
			}
			if m.ContextToken != "" {
				d.rememberContextToken(m.FromUserID, m.ContextToken)
			}
			var parts []string
			for _, item := range m.ItemList {
				if item.Type == 1 && item.TextItem != nil {
					if t := strings.TrimSpace(item.TextItem.Text); t != "" {
						parts = append(parts, t)
					}
				}
			}
			text := strings.Join(parts, "\n")
			if text == "" {
				continue
			}
			if err := c.Receive(ctx, m.FromUserID, imMessage{
				EventID:        strconv.FormatInt(m.MessageID, 10),
				MessageID:      strconv.FormatInt(m.MessageID, 10),
				SenderID:       m.FromUserID,
				Text:           text,
				Direct:         true,
				Mentioned:      true,
				OpaqueSenderID: true,
			}); err != nil {
				return err
			}
		}
		d.mu.Lock()
		cursor.CtxTokens = make(map[string]string, len(d.ctxTokens))
		for k, v := range d.ctxTokens {
			cursor.CtxTokens[k] = v
		}
		d.mu.Unlock()
		if encoded, err := json.Marshal(cursor); err == nil {
			_ = c.SaveCursor(string(encoded))
		}
	}
	return ctx.Err()
}

func (d *weixinDriver) Send(ctx context.Context, c *imConnection, ch bot.ChannelConfig, eff bot.ChannelEffect) (string, error) {
	base, err := weixinBaseURL(c.Config["base_url"])
	if err != nil {
		return "", err
	}
	token := strings.TrimSpace(c.Config["bot_token"])
	if token == "" {
		return "", errIMNotConnected
	}
	target := effectiveIMTarget(ch, eff)
	if target == "" {
		return "", errors.New("missing WeChat recipient target")
	}
	text := imDeliveryText(eff)
	if text == "" {
		return "", nil
	}
	payload := map[string]any{
		"msg": map[string]any{
			"from_user_id":  "",
			"to_user_id":    target,
			"client_id":     eff.ID,
			"message_type":  2,
			"message_state": 2,
			"context_token": d.contextToken(target),
			"item_list": []weixinMsgItem{
				{Type: 1, TextItem: &weixinTextItem{Text: text}},
			},
		},
		"base_info": weixinBaseInfo{ChannelVersion: weixinChannelVersion},
	}
	if err := c.JSON(ctx, http.MethodPost, base+"/ilink/bot/sendmessage", weixinHeaders(token), payload, nil); err != nil {
		return "", err
	}
	return eff.ID, nil
}

// telegramDriver implements Telegram Bot API getUpdates + sendMessage over HTTPS.
type telegramDriver struct{}

func newTelegramDriver() imDriver { return &telegramDriver{} }

func (d *telegramDriver) Run(ctx context.Context, c *imConnection) error {
	token := strings.TrimSpace(c.Config["bot_token"])
	if token == "" {
		return errIMNotConnected
	}
	var offset int64
	if raw, err := c.Cursor(); err == nil && raw != "" {
		offset, _ = strconv.ParseInt(raw, 10, 64)
	}
	c.Connected()
	for ctx.Err() == nil {
		var resp struct {
			OK     bool `json:"ok"`
			Result []struct {
				UpdateID int64 `json:"update_id"`
				Message  *struct {
					MessageID int64  `json:"message_id"`
					Text      string `json:"text"`
					Chat      struct {
						ID   int64  `json:"id"`
						Type string `json:"type"`
					} `json:"chat"`
					From struct {
						ID        int64  `json:"id"`
						FirstName string `json:"first_name"`
						Username  string `json:"username"`
					} `json:"from"`
				} `json:"message"`
			} `json:"result"`
		}
		endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/getUpdates?timeout=25&offset=%d", url.PathEscape(token), offset)
		if err := c.JSON(ctx, http.MethodGet, endpoint, nil, nil, &resp); err != nil {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return err
		}
		for _, upd := range resp.Result {
			if upd.Message != nil && strings.TrimSpace(upd.Message.Text) != "" {
				m := upd.Message
				name := strings.TrimSpace(m.From.FirstName)
				if name == "" {
					name = m.From.Username
				}
				if err := c.Receive(ctx, strconv.FormatInt(m.Chat.ID, 10), imMessage{
					EventID:   strconv.FormatInt(upd.UpdateID, 10),
					MessageID: strconv.FormatInt(m.MessageID, 10),
					SenderID:  strconv.FormatInt(m.From.ID, 10),
					Name:      name,
					Text:      m.Text,
					Direct:    m.Chat.Type == "private",
					Mentioned: m.Chat.Type == "private",
				}); err != nil {
					return err
				}
			}
			if upd.UpdateID >= offset {
				offset = upd.UpdateID + 1
				_ = c.SaveCursor(strconv.FormatInt(offset, 10))
			}
		}
	}
	return ctx.Err()
}

func (d *telegramDriver) Send(ctx context.Context, c *imConnection, ch bot.ChannelConfig, eff bot.ChannelEffect) (string, error) {
	token := strings.TrimSpace(c.Config["bot_token"])
	if token == "" {
		return "", errIMNotConnected
	}
	target := effectiveIMTarget(ch, eff)
	if target == "" {
		return "", errors.New("missing Telegram chat target")
	}
	text := imDeliveryText(eff)
	if text == "" {
		return "", nil
	}
	body := map[string]any{
		"chat_id": target,
		"text":    text,
	}
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(body)
	endpoint := fmt.Sprintf("https://api.telegram.org/bot%s/sendMessage", url.PathEscape(token))
	if err := c.JSON(ctx, http.MethodPost, endpoint, nil, body, nil); err != nil {
		return "", err
	}
	return eff.ID, nil
}
