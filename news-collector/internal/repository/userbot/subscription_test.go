package userbot

import (
	"testing"

	"github.com/gotd/td/tg"
)

func TestSubscriptionEvidence(t *testing.T) {
	msg := &tg.Message{
		Message: "Чтобы писать в чат, необходимо подписаться на канал: @OneChannel",
		PeerID:  &tg.PeerChannel{ChannelID: 10},
		ReplyMarkup: &tg.ReplyInlineMarkup{Rows: []tg.KeyboardInlineButtonRow{{Buttons: []tg.KeyboardInlineButton{
			{Type: &tg.InlineButtonTypeURL{URL: "https://t.me/onechannel"}},
		}}}},
	}
	if name, ok := oneGateChannel(msg); !ok || name != "onechannel" {
		t.Fatalf("the same public channel in text and a button was not recognized: %q", name)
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
}
