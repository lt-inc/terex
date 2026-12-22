package userbot

import (
	"context"
	"errors"
	"time"

	"github.com/gotd/td/constant"
	"github.com/gotd/td/telegram/peers"
	"github.com/gotd/td/telegram/query/dialogs"
	"github.com/gotd/td/tg"

	"terex/news-collector/internal/domain"
)

// ChannelHistory reads counters only. Never resolve invites, join a channel,
// mark messages read or increment view counts.
func (m *Manager) ChannelHistory(ctx context.Context, id int64, username string, now time.Time) (map[int]domain.ChannelReach, error) {
	h, err := m.ready()
	if err != nil {
		return nil, err
	}
	var input tg.InputPeerClass
	if username != "" {
		peer, e := h.peers.ResolveDomain(ctx, username)
		if e != nil {
			return nil, wrapRPC(e)
		}
		if ch, ok := peer.(peers.Channel); ok && int64(ch.TDLibPeerID()) == id {
			input = ch.InputPeer()
		}
	} else if target := constant.TDLibPeerID(id); target.IsChannel() {
		// For private channels the access hash belongs to this user account.
		it := dialogs.NewQueryBuilder(h.api).GetDialogs().BatchSize(100).Iter()
		for n := 0; n < 500 && it.Next(ctx); n++ {
			if ch, ok := it.Value().Peer.(*tg.InputPeerChannel); ok && ch.ChannelID == target.ToPlain() {
				input = ch
				break
			}
		}
		if e := it.Err(); e != nil {
			return nil, wrapRPC(e)
		}
	}
	if input == nil {
		return nil, errors.New("channel not available")
	}
	var messages []*tg.Message
	offset := 0
	var oldest int
	for page := 0; page < 5; page++ {
		if m.Status().Paused {
			return nil, ErrNotReady
		}
		result, err := h.api.MessagesGetHistory(ctx, &tg.MessagesGetHistoryRequest{Peer: input, OffsetID: offset, Limit: 100})
		if err != nil {
			return nil, wrapRPC(err)
		}
		history, ok := result.AsModified()
		if !ok {
			return nil, errors.New("missing history")
		}
		list := history.GetMessages()
		if len(list) == 0 {
			oldest = 0
			break
		}
		for _, item := range list {
			offset = item.GetID()
			if dated, ok := item.(interface{ GetDate() int }); ok {
				oldest = dated.GetDate()
			}
			if msg, ok := item.(*tg.Message); ok && msg.Post {
				messages = append(messages, msg)
			}
		}
		if len(list) < 100 {
			oldest = 0
			break
		}
		if oldest > 0 && int64(oldest) <= now.Add(-30*24*time.Hour).Unix() {
			break
		}
	}
	return summarize(messages, now, oldest), nil
}

func summarize(messages []*tg.Message, now time.Time, oldest int) map[int]domain.ChannelReach {
	out := map[int]domain.ChannelReach{}
	for _, days := range []int{1, 7, 30} {
		since := now.Add(-time.Duration(days) * 24 * time.Hour).Unix()
		reach := domain.ChannelReach{Partial: int64(oldest) > since}
		// Telegram exposes one item per attachment. Count the album once.
		albums := map[int64]domain.ChannelReach{}
		for _, m := range messages {
			if int64(m.Date) < since {
				continue
			}
			var comments int
			if m.Replies.Comments {
				comments = m.Replies.Replies
			}
			prev := albums[m.GroupedID]
			if m.GroupedID == 0 || prev.Posts == 0 {
				reach.Posts++
			}
			reach.Views += max(0, int64(m.Views)-prev.Views)
			reach.Forwards += max(0, int64(m.Forwards)-prev.Forwards)
			reach.Comments += max(0, int64(comments)-prev.Comments)
			if m.GroupedID != 0 {
				albums[m.GroupedID] = domain.ChannelReach{Posts: 1, Views: max(prev.Views, int64(m.Views)), Forwards: max(prev.Forwards, int64(m.Forwards)), Comments: max(prev.Comments, int64(comments))}
			}
		}
		out[days] = reach
	}
	return out
}
