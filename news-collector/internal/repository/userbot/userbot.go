// Package userbot is a Telegram user account (MTProto, not the Bot API): it joins chats and posts
// there as a person. The account is logged in from the panel (phone, code, 2FA password); the
// session is kept by the caller's SessionStorage, so a restart does not ask for the code again.
package userbot

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/proxy"

	"github.com/gotd/td/telegram"
	"github.com/gotd/td/telegram/auth"
	"github.com/gotd/td/telegram/dcs"
	"github.com/gotd/td/telegram/deeplink"
	"github.com/gotd/td/telegram/message"
	"github.com/gotd/td/telegram/message/html"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/telegram/uploader"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgerr"
)

// Connection states reported to the panel.
const (
	StateDisabled     = "disabled"      // no api id / hash configured
	StateConnecting   = "connecting"    // connecting to Telegram
	StateNeedLogin    = "need_login"    // connected, the account is not signed in
	StateCodeSent     = "code_sent"     // waiting for the code from Telegram
	StateNeedPassword = "need_password" // waiting for the 2FA password
	StateReady        = "ready"
)

var (
	ErrNotReady  = errors.New("the userbot account is not signed in")
	ErrBadState  = errors.New("this step does not fit the current login state")
	ErrBadCode   = errors.New("the code is wrong or expired")
	ErrBadPasswd = errors.New("the password is wrong")
)

// FloodError means Telegram asks to wait before the next request.
type FloodError struct{ Wait time.Duration }

func (e *FloodError) Error() string { return fmt.Sprintf("flood wait %s", e.Wait.Round(time.Second)) }

// Status is what the panel shows about the account.
type Status struct {
	Slots        int    `json:"slots"`
	ReadyCount   int    `json:"ready_count"`
	State        string `json:"state"`
	Phone        string `json:"phone,omitempty"`
	Username     string `json:"username,omitempty"`
	Name         string `json:"name,omitempty"`
	UserID       int64  `json:"user_id,omitempty"`
	LastError    string `json:"last_error,omitempty"`
	CodeDelivery string `json:"code_delivery,omitempty"`
}

// Chat is a resolved destination.
type Chat struct {
	Title string
	ID    int64
	peer  peers.Peer
	h     *handle
	topic int
}

// Image is a picture to attach to a post.
type Image struct {
	Name string
	Data []byte
}

type Config struct {
	APIID   int
	APIHash string
	Proxy   string // optional socks5://[user:pass@]host:port for MTProto
	Storage telegram.SessionStorage
	Log     *slog.Logger
}

// Manager keeps one MTProto connection alive and serves requests on it.
type Manager struct {
	cfg Config
	log *slog.Logger

	mu           sync.Mutex
	h            *handle
	state        string
	phone        string
	codeHash     string
	codeDelivery string
	lastErr      string
	self         *tg.User
	restartCh    chan struct{}
	watch        *SubscriptionWatch
}

type handle struct {
	client *telegram.Client
	api    *tg.Client
	peers  *peers.Manager
}

func New(cfg Config) *Manager {
	log := cfg.Log
	if log == nil {
		log = slog.Default()
	}
	m := &Manager{cfg: cfg, log: log.With("component", "userbot"), state: StateDisabled, restartCh: make(chan struct{}, 1)}
	if cfg.APIID != 0 && cfg.APIHash != "" {
		m.state = StateConnecting
	}
	return m
}

// Configured reports whether api id and hash are set.
func (m *Manager) Configured() bool { return m.cfg.APIID != 0 && m.cfg.APIHash != "" }

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	st := Status{State: m.state, Phone: m.phone, LastError: m.lastErr}
	if m.state == StateCodeSent {
		st.CodeDelivery = m.codeDelivery
	}
	if m.self != nil {
		st.Username, st.UserID = m.self.Username, m.self.ID
		st.Name = strings.TrimSpace(m.self.FirstName + " " + m.self.LastName)
		if m.self.Phone != "" {
			st.Phone = m.self.Phone
		}
	}
	return st
}

// Ready reports whether the account can send now.
func (m *Manager) Ready() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.state == StateReady && m.h != nil
}

func (m *Manager) set(state string, err error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.state = state
	if err != nil {
		m.lastErr = err.Error()
	}
}

func (m *Manager) dialer() (dcs.DialFunc, error) {
	if m.cfg.Proxy == "" {
		return nil, nil
	}
	u, err := url.Parse(m.cfg.Proxy)
	if err != nil || u.Host == "" {
		return nil, errors.New("USERBOT_PROXY must look like socks5://host:port")
	}
	d, err := proxy.FromURL(u, proxy.Direct)
	if err != nil {
		return nil, err
	}
	cd, ok := d.(proxy.ContextDialer)
	if !ok {
		return func(ctx context.Context, network, addr string) (net.Conn, error) { return d.Dial(network, addr) }, nil
	}
	return cd.DialContext, nil
}

// Run connects and reconnects until the context ends.
func (m *Manager) Run(ctx context.Context) {
	if !m.Configured() {
		m.log.Info("userbot disabled: USERBOT_API_ID / USERBOT_API_HASH are not set")
		return
	}
	dial, err := m.dialer()
	if err != nil {
		m.set(StateDisabled, err)
		m.log.Error("userbot proxy is invalid", "err", err)
		return
	}
	for ctx.Err() == nil {
		err := m.session(ctx, dial)
		if ctx.Err() != nil {
			return
		}
		if err != nil {
			m.set(StateConnecting, err)
			m.log.Warn("userbot connection ended", "err", err)
		}
		t := time.NewTimer(10 * time.Second)
		select {
		case <-ctx.Done():
			t.Stop()
			return
		case <-t.C:
		case <-m.restartCh:
			t.Stop()
		}
	}
}

func (m *Manager) session(ctx context.Context, dial dcs.DialFunc) error {
	var h *handle
	opts := telegram.Options{SessionStorage: m.cfg.Storage, UpdateHandler: telegram.UpdateHandlerFunc(func(ctx context.Context, u tg.UpdatesClass) error {
		m.mu.Lock()
		active := h
		m.mu.Unlock()
		return m.gateUpdates(ctx, active, u)
	})}
	if dial != nil {
		opts.Resolver = dcs.Plain(dcs.PlainOptions{Dial: dial})
	}
	client := telegram.NewClient(m.cfg.APIID, m.cfg.APIHash, opts)
	runCtx, cancel := context.WithCancel(ctx)
	defer cancel()
	return client.Run(runCtx, func(ctx context.Context) error {
		api := client.API()
		st, err := client.Auth().Status(ctx)
		if err != nil {
			return err
		}
		m.mu.Lock()
		h = &handle{client: client, api: api, peers: peers.Options{}.Build(api)}
		m.h, m.lastErr, m.codeHash, m.codeDelivery = h, "", "", ""
		if st.Authorized {
			m.state, m.self = StateReady, st.User
		} else {
			m.state, m.self = StateNeedLogin, nil
		}
		m.mu.Unlock()
		m.log.Info("userbot connected", "authorized", st.Authorized)
		defer func() {
			m.mu.Lock()
			m.h = nil
			m.mu.Unlock()
		}()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-m.restartCh:
			cancel()
			return nil
		}
	})
}

func (m *Manager) handle() (*handle, string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.h == nil {
		return nil, m.state, ErrNotReady
	}
	return m.h, m.state, nil
}

// ---- login ----

// StartLogin asks Telegram to send a code to the phone (the app of the account, or SMS).
func (m *Manager) StartLogin(ctx context.Context, phone string) error {
	h, state, err := m.handle()
	if err != nil {
		return fmt.Errorf("not connected to Telegram yet (%s), retry in a few seconds", state)
	}
	if state == StateReady {
		return fmt.Errorf("%w: already signed in", ErrBadState)
	}
	phone = strings.TrimSpace(phone)
	sent, err := h.client.Auth().SendCode(ctx, phone, auth.SendCodeOptions{})
	if err != nil {
		return wrapRPC(err)
	}
	s, ok := sent.(*tg.AuthSentCode)
	if !ok {
		return fmt.Errorf("unexpected answer %T", sent)
	}
	delivery := codeDelivery(s.Type)
	m.mu.Lock()
	m.phone, m.codeHash, m.state, m.lastErr = phone, s.PhoneCodeHash, StateCodeSent, ""
	m.codeDelivery = delivery
	m.mu.Unlock()
	m.log.Info("userbot login code requested", "delivery", delivery)
	return nil
}

// codeDelivery exposes only the method, without Telegram's response payload.
func codeDelivery(t tg.AuthSentCodeTypeClass) string {
	switch t.(type) {
	case *tg.AuthSentCodeTypeApp:
		return "telegram_app"
	case *tg.AuthSentCodeTypeSMS:
		return "sms"
	case *tg.AuthSentCodeTypeSMSWord:
		return "sms_word"
	case *tg.AuthSentCodeTypeSMSPhrase:
		return "sms_phrase"
	case *tg.AuthSentCodeTypeCall:
		return "call"
	case *tg.AuthSentCodeTypeFlashCall:
		return "flash_call"
	case *tg.AuthSentCodeTypeMissedCall:
		return "missed_call"
	case *tg.AuthSentCodeTypeEmailCode:
		return "email"
	case *tg.AuthSentCodeTypeSetUpEmailRequired:
		return "email_setup"
	case *tg.AuthSentCodeTypeFragmentSMS:
		return "fragment"
	case *tg.AuthSentCodeTypeFirebaseSMS:
		return "firebase_sms"
	default:
		return "unknown"
	}
}

// SubmitCode finishes the login, or asks for the 2FA password.
func (m *Manager) SubmitCode(ctx context.Context, code string) error {
	h, state, err := m.handle()
	if err != nil {
		return err
	}
	m.mu.Lock()
	phone, hash := m.phone, m.codeHash
	m.mu.Unlock()
	if state != StateCodeSent || hash == "" {
		return ErrBadState
	}
	_, err = h.client.Auth().SignIn(ctx, phone, strings.TrimSpace(code), hash)
	switch {
	case errors.Is(err, auth.ErrPasswordAuthNeeded):
		m.set(StateNeedPassword, nil)
		return nil
	case err != nil:
		if tgerr.Is(err, "PHONE_CODE_INVALID", "PHONE_CODE_EXPIRED", "PHONE_CODE_EMPTY") {
			return ErrBadCode
		}
		return wrapRPC(err)
	}
	return m.finishLogin(ctx, h)
}

func (m *Manager) SubmitPassword(ctx context.Context, password string) error {
	h, state, err := m.handle()
	if err != nil {
		return err
	}
	if state != StateNeedPassword {
		return ErrBadState
	}
	if _, err = h.client.Auth().Password(ctx, password); err != nil {
		if errors.Is(err, auth.ErrPasswordInvalid) || tgerr.Is(err, "PASSWORD_HASH_INVALID") {
			return ErrBadPasswd
		}
		return wrapRPC(err)
	}
	return m.finishLogin(ctx, h)
}

func (m *Manager) finishLogin(ctx context.Context, h *handle) error {
	me, err := h.client.Self(ctx)
	if err != nil {
		return wrapRPC(err)
	}
	m.mu.Lock()
	m.state, m.self, m.codeHash, m.lastErr = StateReady, me, "", ""
	m.mu.Unlock()
	m.log.Info("userbot signed in", "user", me.ID)
	return nil
}

// Logout ends the session on Telegram's side and forgets it; the connection restarts unauthorized.
func (m *Manager) Logout(ctx context.Context, forget func(context.Context) error) error {
	if h, _, err := m.handle(); err == nil {
		if _, err := h.api.AuthLogOut(ctx); err != nil {
			m.log.Warn("userbot logout request failed", "err", err)
		}
	}
	if forget != nil {
		if err := forget(ctx); err != nil {
			return err
		}
	}
	select {
	case m.restartCh <- struct{}{}:
	default:
	}
	m.set(StateConnecting, nil)
	return nil
}

// ---- chats ----

func (m *Manager) ready() (*handle, error) {
	h, state, err := m.handle()
	if err != nil {
		return nil, err
	}
	if state != StateReady {
		return nil, ErrNotReady
	}
	return h, nil
}

// Join resolves a chat (@name, t.me/name, t.me/+hash invite) and joins it when needed.
func (m *Manager) Join(ctx context.Context, ref string) (Chat, error) {
	h, err := m.ready()
	if err != nil {
		return Chat{}, err
	}
	p, err := m.resolve(ctx, h, ref)
	if err != nil {
		return Chat{}, err
	}
	switch c := p.(type) {
	case peers.Channel:
		if c.IsBroadcast() {
			return Chat{}, errors.New("broadcast destination must be a group")
		}
		if !isInvite(ref) {
			if err := c.Join(ctx); err != nil && !tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
				return Chat{}, wrapRPC(err)
			}
		}
		return Chat{Title: c.VisibleName(), ID: c.ID(), peer: c, h: h}, nil
	case peers.Chat:
		return Chat{Title: c.VisibleName(), ID: c.ID(), peer: c, h: h}, nil
	}
	return Chat{}, errors.New("this is a person, not a chat")
}

// JoinCampaignGroup binds the verified group ID before issuing a join. An old
// catalog alias cannot cause a join or send to a different public group.
func (m *Manager) JoinCampaignGroup(ctx context.Context, ref string, expectedGroupID int64, topicID int) (Chat, error) {
	if expectedGroupID <= 0 || !strings.HasPrefix(ref, "@") || isInvite(ref) {
		return Chat{}, errors.New("campaign destination must be a named supergroup")
	}
	h, err := m.ready()
	if err != nil {
		return Chat{}, err
	}
	peer, err := m.resolve(ctx, h, ref)
	if err != nil {
		return Chat{}, err
	}
	group, ok := peer.(peers.Channel)
	if !ok || !group.IsSupergroup() || group.ID() != expectedGroupID {
		return Chat{}, errors.New("campaign group differs from the authorized Telegram ID")
	}
	if group.Raw().Forum != (topicID > 0) {
		return Chat{}, errors.New("campaign topic scope differs from the resolved Telegram group")
	}
	if err := group.Join(ctx); err != nil && !tgerr.Is(err, "USER_ALREADY_PARTICIPANT") {
		return Chat{}, wrapRPC(err)
	}
	if topicID > 0 {
		topics, err := h.api.MessagesGetForumTopicsByID(ctx, &tg.MessagesGetForumTopicsByIDRequest{
			Peer: group.InputPeer(), Topics: []int{topicID},
		})
		if err != nil {
			return Chat{}, wrapRPC(err)
		}
		if len(topics.Topics) != 1 {
			return Chat{}, errors.New("campaign topic is unavailable")
		}
		topic, ok := topics.Topics[0].(*tg.ForumTopic)
		if !ok || topic.ID != topicID || topic.Closed || topic.Hidden {
			return Chat{}, errors.New("campaign topic is closed or unavailable")
		}
	}
	return Chat{Title: group.VisibleName(), ID: group.ID(), peer: group, h: h, topic: topicID}, nil
}

func isInvite(ref string) bool {
	r := strings.ToLower(ref)
	return strings.Contains(r, "t.me/+") || strings.Contains(r, "t.me/joinchat/") || strings.HasPrefix(r, "tg://join") || strings.HasPrefix(r, "tg:join")
}

func IsJoinRequestSent(err error) bool {
	return tgerr.Is(err, "INVITE_REQUEST_SENT")
}

// JoinApproved checks membership without issuing another join request.
func (m *Manager) JoinApproved(ctx context.Context, ref string) (bool, error) {
	h, err := m.ready()
	if err != nil {
		return false, err
	}
	if isInvite(ref) {
		link, err := deeplink.Expect(ref, deeplink.Join)
		if err != nil {
			return false, err
		}
		invite, err := h.api.MessagesCheckChatInvite(ctx, link.Args.Get("invite"))
		if err != nil {
			return false, wrapRPC(err)
		}
		_, member := invite.(*tg.ChatInviteAlready)
		return member, nil
	}
	peer, err := m.resolve(ctx, h, ref)
	if err != nil {
		return false, err
	}
	channel, ok := peer.(peers.Channel)
	if !ok || !channel.IsSupergroup() {
		return false, nil
	}
	result, err := h.api.ChannelsGetParticipant(ctx, &tg.ChannelsGetParticipantRequest{
		Channel: channel.InputChannel(), Participant: &tg.InputPeerSelf{},
	})
	if tgerr.Is(err, "USER_NOT_PARTICIPANT", "CHANNEL_PRIVATE") {
		return false, nil
	}
	if err != nil {
		return false, wrapRPC(err)
	}
	switch result.Participant.(type) {
	case *tg.ChannelParticipantSelf, *tg.ChannelParticipant, *tg.ChannelParticipantAdmin, *tg.ChannelParticipantCreator:
		return true, nil
	default:
		return false, nil
	}
}

func (c Chat) GroupChannelID() int64 {
	if p, ok := c.peer.(peers.Channel); ok && p.IsSupergroup() {
		return c.ID
	}
	return 0
}

func (m *Manager) resolve(ctx context.Context, h *handle, ref string) (peers.Peer, error) {
	ref = strings.TrimSpace(ref)
	var (
		p   peers.Peer
		err error
	)
	if isInvite(ref) {
		p, err = h.peers.JoinLink(ctx, ref)
	} else {
		p, err = h.peers.Resolve(ctx, strings.TrimPrefix(ref, "@"))
	}
	if err != nil {
		return nil, wrapRPC(err)
	}
	return p, nil
}

// Send posts the HTML text (with the picture as its caption when one is given) and returns the message id.
func (m *Manager) SendJoined(ctx context.Context, chat Chat, text string, img *Image) (int, error) {
	h, err := m.ready()
	if err != nil {
		return 0, err
	}
	if chat.h != h || chat.peer == nil {
		return 0, ErrNotReady
	}
	peer := chat.peer.InputPeer()
	b := message.NewSender(h.api).To(peer)
	if chat.topic > 1 {
		b.Reply(chat.topic)
	}
	var upd tg.UpdatesClass
	styled := html.String(nil, text)
	if img != nil {
		file, uerr := uploader.NewUploader(h.api).FromBytes(ctx, img.Name, img.Data)
		if uerr != nil {
			return 0, wrapRPC(uerr)
		}
		upd, err = b.Media(ctx, message.UploadedPhoto(file, styled))
	} else {
		upd, err = b.NoWebpage().StyledText(ctx, styled)
	}
	if err != nil {
		return 0, wrapRPC(err)
	}
	return messageID(upd, peer), nil
}

// Exists tells whether the message is still in the chat (moderation bots delete foreign posts).
func (m *Manager) Exists(ctx context.Context, ref string, id int) (bool, error) {
	h, err := m.ready()
	if err != nil {
		return false, err
	}
	p, err := m.resolve(ctx, h, ref)
	if err != nil {
		return false, err
	}
	ids := []tg.InputMessageClass{&tg.InputMessageID{ID: id}}
	var res tg.MessagesMessagesClass
	switch c := p.(type) {
	case peers.Channel:
		res, err = h.api.ChannelsGetMessages(ctx, &tg.ChannelsGetMessagesRequest{Channel: c.InputChannel(), ID: ids})
	default:
		res, err = h.api.MessagesGetMessages(ctx, ids)
	}
	if err != nil {
		return false, wrapRPC(err)
	}
	mod, ok := res.AsModified()
	if !ok {
		return false, fmt.Errorf("unexpected answer %T", res)
	}
	for _, msg := range mod.GetMessages() {
		if mm, ok := msg.(*tg.Message); ok && mm.ID == id {
			return true, nil
		}
	}
	return false, nil
}

func messageID(u tg.UpdatesClass, peer tg.InputPeerClass) int {
	switch v := u.(type) {
	case *tg.UpdateShortSentMessage:
		return v.ID
	case *tg.Updates:
		return fromUpdates(v.Updates, peer)
	case *tg.UpdatesCombined:
		return fromUpdates(v.Updates, peer)
	}
	return 0
}

func fromUpdates(list []tg.UpdateClass, peer tg.InputPeerClass) int {
	var id int
	for _, u := range list {
		var message tg.MessageClass
		switch v := u.(type) {
		case *tg.UpdateNewChannelMessage:
			message = v.Message
		case *tg.UpdateNewMessage:
			message = v.Message
		}
		m, ok := message.(*tg.Message)
		if !ok || !m.Out || !matchesOutputPeer(peer, m.PeerID) {
			continue
		}
		if id != 0 && id != m.ID {
			return 0
		}
		id = m.ID
	}
	return id
}

func matchesOutputPeer(input tg.InputPeerClass, output tg.PeerClass) bool {
	switch p := input.(type) {
	case *tg.InputPeerChannel:
		q, ok := output.(*tg.PeerChannel)
		return ok && p.ChannelID == q.ChannelID
	case *tg.InputPeerChat:
		q, ok := output.(*tg.PeerChat)
		return ok && p.ChatID == q.ChatID
	default:
		return false
	}
}

// wrapRPC turns Telegram's flood control into a FloodError and keeps other errors readable.
func wrapRPC(err error) error {
	if err == nil {
		return nil
	}
	if d, ok := tgerr.AsFloodWait(err); ok {
		return &FloodError{Wait: d}
	}
	if rpc, ok := errors.AsType[*tgerr.Error](err); ok {
		return fmt.Errorf("telegram: %s: %w", rpc.Type, err)
	}
	return err
}
