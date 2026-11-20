// Package telegram publishes rendered clips to Telegram channels through the Bot API.
//
// One bot (TELEGRAM_BOT_TOKEN, held only by gpu-be) is added as an administrator with the
// "post messages" right to every destination channel. A Terex account of platform "telegram"
// is one channel; its remote id is the numeric chat id (-100…).
package telegram

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"terex/gpu-be/internal/domain"
)

const (
	DefaultBaseURL = "https://api.telegram.org"
	// DefaultMaxUpload is the cloud Bot API limit for files sent by a bot. A local Bot API
	// server (TELEGRAM_API_URL) accepts up to 2000 MB.
	DefaultMaxUpload = 50 << 20
	captionLimit     = 1024 // characters of a media caption
)

// APIError is a definitive answer of the Bot API: Telegram replied, so no message was created.
type APIError struct {
	Status      int
	Description string
	RetryAfter  time.Duration
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Telegram Bot API HTTP %d: %s", e.Status, e.Description)
}
func (e *APIError) Retryable() bool                   { return e.Status == 429 || e.Status >= 500 }
func (e *APIError) RetryAfterDuration() time.Duration { return e.RetryAfter }

// ReconnectRequired: the bot lost access to the channel (kicked, rights revoked, channel deleted).
func (e *APIError) ReconnectRequired() bool {
	d := strings.ToLower(e.Description)
	return e.Status == 401 || e.Status == 403 || strings.Contains(d, "chat not found") || strings.Contains(d, "not enough rights")
}

// NotDelivered tells the publish worker that the post certainly does not exist.
func (e *APIError) NotDelivered() bool { return true }

// transportError never carries the request URL: it contains the bot token.
type transportError struct{ msg string }

func (e *transportError) Error() string { return "Telegram HTTP transport failed: " + e.msg }

type Client struct {
	Token     string
	BaseURL   string
	MaxUpload int64
	HTTP      *http.Client // API calls
	Upload    *http.Client // video uploads (long timeout)

	mu    sync.Mutex
	botID int64
}

func New(token, baseURL string, maxUpload int64) *Client {
	if baseURL == "" {
		baseURL = DefaultBaseURL
	}
	if maxUpload <= 0 {
		maxUpload = DefaultMaxUpload
	}
	return &Client{Token: strings.TrimSpace(token), BaseURL: strings.TrimRight(baseURL, "/"), MaxUpload: maxUpload,
		HTTP: &http.Client{Timeout: 30 * time.Second}, Upload: &http.Client{Timeout: 15 * time.Minute}}
}

func (c *Client) Configured() bool { return c != nil && c.Token != "" }

type envelope struct {
	OK          bool            `json:"ok"`
	Result      json.RawMessage `json:"result"`
	ErrorCode   int             `json:"error_code"`
	Description string          `json:"description"`
	Parameters  struct {
		RetryAfter int `json:"retry_after"`
	} `json:"parameters"`
}

// errNotJSON: the answer did not come from the Bot API (a proxy page, a cut connection).
var errNotJSON = errors.New("response is not a Bot API answer")

func (c *Client) do(ctx context.Context, hc *http.Client, method string, body io.Reader, contentType string, out any) error {
	if !c.Configured() {
		return &APIError{Status: 401, Description: "TELEGRAM_BOT_TOKEN is not configured on gpu-be"}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/bot"+c.Token+"/"+method, body)
	if err != nil {
		return &transportError{msg: "cannot build request"}
	}
	req.Header.Set("Content-Type", contentType)
	resp, err := hc.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return &transportError{msg: err.Error()}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return &transportError{msg: "reading response: " + err.Error()}
	}
	var env envelope
	if json.Unmarshal(raw, &env) != nil || (!env.OK && env.Description == "") {
		return fmt.Errorf("%w (HTTP %d)", errNotJSON, resp.StatusCode)
	}
	if !env.OK {
		status := env.ErrorCode
		if status == 0 {
			status = resp.StatusCode
		}
		return &APIError{Status: status, Description: env.Description, RetryAfter: time.Duration(env.Parameters.RetryAfter) * time.Second}
	}
	if out == nil {
		return nil
	}
	if err = json.Unmarshal(env.Result, out); err != nil {
		return fmt.Errorf("%w: %v", errNotJSON, err)
	}
	return nil
}

func (c *Client) call(ctx context.Context, method string, params map[string]any, out any) error {
	b, _ := json.Marshal(params)
	return c.do(ctx, c.HTTP, method, bytes.NewReader(b), "application/json", out)
}

func (c *Client) me(ctx context.Context) (int64, error) {
	c.mu.Lock()
	id := c.botID
	c.mu.Unlock()
	if id != 0 {
		return id, nil
	}
	var u struct {
		ID int64 `json:"id"`
	}
	if err := c.call(ctx, "getMe", nil, &u); err != nil {
		return 0, err
	}
	c.mu.Lock()
	c.botID = u.ID
	c.mu.Unlock()
	return u.ID, nil
}

// Chat is a channel as the bot sees it.
type Chat struct {
	ID       string `json:"id"` // numeric chat id, e.g. -1001234567890
	Title    string `json:"title"`
	Username string `json:"username,omitempty"`
	Type     string `json:"type"`
	CanPost  bool   `json:"can_post"`
	Problem  string `json:"problem,omitempty"` // why the bot cannot post here
}

var (
	usernameRe = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{3,31}$`)
	chatIDRe   = regexp.MustCompile(`^-?\d{5,20}$`)
)

// ChatRef turns user input (@name, t.me link, numeric id) into a Bot API chat_id.
func ChatRef(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if chatIDRe.MatchString(s) {
		return s, nil
	}
	if strings.Contains(s, "t.me/") || strings.Contains(s, "telegram.me/") {
		if !strings.Contains(s, "://") {
			s = "https://" + s
		}
		u, err := url.Parse(s)
		if err != nil {
			return "", fmt.Errorf("invalid Telegram link %q", raw)
		}
		parts := strings.Split(strings.Trim(u.Path, "/"), "/")
		if len(parts) == 0 || parts[0] == "" {
			return "", fmt.Errorf("invalid Telegram link %q", raw)
		}
		if parts[0] == "joinchat" || strings.HasPrefix(parts[0], "+") {
			return "", errors.New("an invite link does not identify a channel: give the @username or the numeric id (-100…) of a private channel")
		}
		if parts[0] == "c" && len(parts) > 1 && chatIDRe.MatchString(parts[1]) {
			return "-100" + parts[1], nil
		}
		s = parts[0]
	}
	s = strings.TrimPrefix(s, "@")
	if !usernameRe.MatchString(s) {
		return "", fmt.Errorf("%q is not a channel @username, t.me link or numeric id", raw)
	}
	return "@" + s, nil
}

// ResolveChat reads the channel and checks that the bot may post to it.
func (c *Client) ResolveChat(ctx context.Context, raw string) (Chat, error) {
	ref, err := ChatRef(raw)
	if err != nil {
		return Chat{}, err
	}
	var ch struct {
		ID       int64  `json:"id"`
		Title    string `json:"title"`
		Username string `json:"username"`
		Type     string `json:"type"`
	}
	if err = c.call(ctx, "getChat", map[string]any{"chat_id": ref}, &ch); err != nil {
		var api *APIError
		if errors.As(err, &api) && (api.Status == 400 || api.Status == 403) {
			return Chat{ID: ref, Problem: "Бот не видит канал: добавьте его администратором канала (" + api.Description + ")"}, nil
		}
		return Chat{}, err
	}
	out := Chat{ID: strconv.FormatInt(ch.ID, 10), Title: ch.Title, Username: ch.Username, Type: ch.Type}
	if ch.Type != "channel" {
		out.Problem = "Это не канал (" + ch.Type + "): публикация поддерживается только в каналы"
		return out, nil
	}
	botID, err := c.me(ctx)
	if err != nil {
		return out, err
	}
	var m struct {
		Status          string `json:"status"`
		CanPostMessages bool   `json:"can_post_messages"`
	}
	if err = c.call(ctx, "getChatMember", map[string]any{"chat_id": ch.ID, "user_id": botID}, &m); err != nil {
		var api *APIError
		if errors.As(err, &api) && (api.Status == 400 || api.Status == 403) {
			out.Problem = "Бот не состоит в канале: добавьте его администратором"
			return out, nil
		}
		return out, err
	}
	switch {
	case m.Status == "creator":
		out.CanPost = true
	case m.Status == "administrator" && m.CanPostMessages:
		out.CanPost = true
	case m.Status == "administrator":
		out.Problem = "У бота нет права «Публикация сообщений» в канале"
	default:
		out.Problem = "Бот не администратор канала: добавьте его администратором с правом публикации"
	}
	return out, nil
}

// PostURL is the public link of a channel post.
func PostURL(username, chatID, messageID string) string {
	if username != "" {
		return "https://t.me/" + username + "/" + messageID
	}
	if id, ok := strings.CutPrefix(chatID, "-100"); ok {
		return "https://t.me/c/" + id + "/" + messageID
	}
	return ""
}

// Caption is the post text: the title and the hashtags (#shorts is a YouTube convention and is dropped).
func Caption(title string, hashtags []string) string {
	var tags []string
	seen := map[string]bool{}
	for _, t := range hashtags {
		t = strings.TrimLeft(strings.TrimSpace(t), "#")
		k := strings.ToLower(t)
		if t == "" || strings.ContainsAny(t, " \t\n") || k == "shorts" || seen[k] {
			continue
		}
		seen[k] = true
		tags = append(tags, "#"+t)
	}
	title = strings.TrimSpace(title)
	tagLine := strings.Join(tags, " ")
	for len([]rune(tagLine)) > captionLimit/2 && len(tags) > 0 {
		tags = tags[:len(tags)-1]
		tagLine = strings.Join(tags, " ")
	}
	room := captionLimit
	if tagLine != "" {
		room -= len([]rune(tagLine)) + 2
	}
	if r := []rune(title); len(r) > room {
		title = strings.TrimSpace(string(r[:max(room-1, 0)])) + "…"
	}
	switch {
	case title == "":
		return tagLine
	case tagLine == "":
		return title
	}
	return title + "\n\n" + tagLine
}

// Publisher implements domain.PublishingProvider for one channel.
//
// sendVideo is a single request without an idempotency key, so Transfer marks the final
// request as started before sending: a lost answer becomes "outcome unknown" (operator
// checks the channel) and never an automatic duplicate post.
type Publisher struct {
	Client *Client
	ChatID string

	caption  string
	username string
}

func (c *Client) Publisher(chatID string) *Publisher { return &Publisher{Client: c, ChatID: chatID} }

func (p *Publisher) Capabilities() domain.PublishingCapabilities {
	return domain.PublishingCapabilities{}
}

func (p *Publisher) Validate(m domain.PublicationMetadata) error {
	if !chatIDRe.MatchString(p.ChatID) {
		return fmt.Errorf("telegram channel id %q is invalid; reconnect the account", p.ChatID)
	}
	p.caption = Caption(m.Title, m.Tags)
	if c := strings.TrimSpace(m.Caption); c != "" {
		if len([]rune(c)) > captionLimit {
			return fmt.Errorf("caption is longer than %d characters", captionLimit)
		}
		p.caption = c
	}
	return nil
}

func (p *Publisher) Prepare(_ context.Context, _ domain.PublicationMetadata, size int64) (domain.UploadSession, error) {
	if size > p.Client.MaxUpload {
		return domain.UploadSession{}, &APIError{Status: 413, Description: fmt.Sprintf("clip is %.1f MB, the Bot API accepts up to %.0f MB; point TELEGRAM_API_URL to a local Bot API server",
			float64(size)/(1<<20), float64(p.Client.MaxUpload)/(1<<20))}
	}
	return domain.UploadSession{URI: "telegram:" + p.ChatID, Size: size}, nil
}

func (p *Publisher) Transfer(ctx context.Context, file string, s domain.UploadSession, checkpoint func(domain.UploadSession) error) (domain.UploadSession, error) {
	if s.FinalRequestStarted {
		return s, fmt.Errorf("%w: a previous sendVideo may have posted the clip; check the channel", domain.ErrUploadUncertain)
	}
	// Preflight: the bot must still be able to post. A failure here sends nothing.
	chat, err := p.Client.ResolveChat(ctx, p.ChatID)
	if err != nil {
		return s, err
	}
	if !chat.CanPost {
		return s, &APIError{Status: 403, Description: chat.Problem}
	}
	p.username = chat.Username
	f, err := os.Open(file)
	if err != nil {
		return s, err
	}
	defer f.Close()

	s.FinalRequestStarted = true
	if err = checkpoint(s); err != nil {
		return s, err
	}
	body, contentType := multipartVideo(p.ChatID, p.caption, f)
	var msg struct {
		MessageID int64 `json:"message_id"`
	}
	if err = p.Client.do(ctx, p.Client.Upload, "sendVideo", body, contentType, &msg); err != nil {
		var api *APIError
		if errors.As(err, &api) {
			return s, err // Telegram answered: nothing was posted
		}
		return s, fmt.Errorf("%w: %v", domain.ErrUploadUncertain, err)
	}
	s.Offset = s.Size
	s.VideoID = strconv.FormatInt(msg.MessageID, 10)
	return s, checkpoint(s)
}

// multipartVideo streams the file instead of buffering a whole clip in memory.
func multipartVideo(chatID, caption string, f *os.File) (io.Reader, string) {
	pr, pw := io.Pipe()
	mw := multipart.NewWriter(pw)
	go func() {
		err := func() error {
			for k, v := range map[string]string{"chat_id": chatID, "caption": caption, "supports_streaming": "true"} {
				if v == "" {
					continue
				}
				if err := mw.WriteField(k, v); err != nil {
					return err
				}
			}
			part, err := mw.CreateFormFile("video", filepath.Base(f.Name()))
			if err != nil {
				return err
			}
			if _, err = io.Copy(part, f); err != nil {
				return err
			}
			return mw.Close()
		}()
		pw.CloseWithError(err)
	}()
	return pr, mw.FormDataContentType()
}

// Inspect: a sent channel post is public at once; the Bot API cannot read it back.
func (p *Publisher) Inspect(_ context.Context, id string) (domain.RemoteVideo, error) {
	return domain.RemoteVideo{ID: id, Privacy: "public", UploadStatus: "processed", ProcessingStatus: "succeeded"}, nil
}

func (p *Publisher) RemoteURL(id string) string { return PostURL(p.username, p.ChatID, id) }
