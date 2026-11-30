package userbot

import (
	"testing"
	"unicode/utf16"

	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/tg"
	"github.com/gotd/td/tgmock"
)

func TestSubscriptionEvidence(t *testing.T) {
	msg := &tg.Message{
		Message: "Чтобы писать в чат, необходимо подписаться на канал: @OneChannel",
		PeerID:  &tg.PeerChannel{ChannelID: 10},
		ReplyMarkup: &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{
			{Type: &tg.InlineButtonTypeURL{URL: "https://t.me/onechannel"}},
		}}}},
	}
	if target, ok := oneGateChannel(msg); !ok || target.username != "onechannel" {
		t.Fatal("the same public channel in text and a button was not recognized")
	}
	msg.Message += " @OtherChannel"
	if _, ok := oneGateChannel(msg); ok {
		t.Fatal("a notice requiring multiple channels must go to manual review")
	}
	reply := &tg.MessageReplyHeader{}
	reply.SetReplyToMsgID(21)
	msg.ReplyTo = reply
	if !relatedNotice(msg, 1, 21) || relatedNotice(msg, 1, 22) {
		t.Fatal("only an exact reply can correlate an acknowledged send")
	}
	reply.SetReplyToPeerID(&tg.PeerChannel{ChannelID: 11})
	if relatedNotice(msg, 1, 21) {
		t.Fatal("a cross-chat reply must not correlate a send")
	}

	prefix := "⚡ Ivan, чтобы писать в чат, необходимо подписаться на канал:\n"
	const hash = "Example_Invite-1234"
	msg.Message = prefix + "@chat"
	msg.Entities = []tg.MessageEntityClass{&tg.MessageEntityTextURL{
		Offset: len(utf16.Encode([]rune(prefix))), Length: len("@chat"), URL: "https://t.me/+" + hash,
	}}
	button := msg.ReplyMarkup.(*tg.ReplyInlineMarkup).Rows[0].Buttons[0].Type.(*tg.InlineButtonTypeURL)
	button.URL = "https://t.me/joinchat/" + hash
	if target, ok := oneGateChannel(msg); !ok || target != (subscriptionTarget{inviteHash: hash}) {
		t.Fatal("the hidden private invitation and matching button must represent one target")
	}
	button.URL = "https://t.me/+example_Invite-1234"
	if _, ok := oneGateChannel(msg); ok {
		t.Fatal("distinct invite hashes must require review")
	}
}

func TestPrivateSubscriptionInvite(t *testing.T) {
	const hash = "Example_Invite-1234"
	mod := tgmock.NewRequire(t)
	mod.ExpectCall(&tg.MessagesCheckChatInviteRequest{Hash: hash}).
		ThenResult(&tg.ChatInvite{Channel: true, Broadcast: true, Photo: &tg.PhotoEmpty{}})
	mod.ExpectCall(&tg.MessagesImportChatInviteRequest{Hash: hash}).
		ThenResult(&tg.MessagesChatInviteJoinResultOk{Updates: &tg.Updates{
			Chats: []tg.ChatClass{&tg.Channel{ID: 42, Broadcast: true, Photo: &tg.ChatPhotoEmpty{}}},
		}})
	mod.ExpectCall(&tg.ChannelsGetParticipantRequest{
		Channel: &tg.InputChannel{ChannelID: 42}, Participant: &tg.InputPeerSelf{},
	}).ThenResult(&tg.ChannelsChannelParticipant{Participant: &tg.ChannelParticipantSelf{UserID: 17}})

	api := tg.NewClient(mod)
	h := &handle{api: api, peers: peers.Options{}.Build(api)}
	m := &Manager{h: h, self: &tg.User{ID: 17}}
	g := &SubscriptionGate{AccountID: 17, w: &SubscriptionWatch{m: m, h: h}}
	if err := g.checkInvite(t.Context(), hash); err != nil || g.ChannelID != 0 {
		t.Fatalf("private invite preview must succeed without a channel ID: %v", err)
	}
	if err := g.Subscribe(t.Context()); err != nil || g.ChannelID != 42 {
		t.Fatalf("subscription must verify membership in the exact imported channel: %v", err)
	}
}
