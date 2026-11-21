// Package telegramgateway answers main-be's questions about Telegram channels with the
// publishing bot, so the bot token never leaves gpu-be.
package telegramgateway

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"terex/gpu-be/internal/repository/telegram"
	"terex/proto/workflow"
)

type Service struct{ Client *telegram.Client }

func (s *Service) TelegramChat(ctx context.Context, q *workflow.TelegramChatRequest) (*workflow.TelegramChat, error) {
	if !s.Client.Configured() {
		return &workflow.TelegramChat{Problem: "На gpu-be не задан TELEGRAM_BOT_TOKEN"}, nil
	}
	if _, err := telegram.ChatRef(q.Chat); err != nil {
		return &workflow.TelegramChat{Configured: true, Problem: err.Error()}, nil
	}
	c, err := s.Client.ResolveChat(ctx, q.Chat)
	if err != nil {
		slog.WarnContext(ctx, "telegram chat check failed", "err", err)
		var api *telegram.APIError
		if errors.As(err, &api) && api.Status == 401 {
			return &workflow.TelegramChat{Configured: true, Problem: "Telegram отклонил токен бота (TELEGRAM_BOT_TOKEN)"}, nil
		}
		return nil, status.Error(codes.Unavailable, err.Error())
	}
	return &workflow.TelegramChat{Configured: true, ID: c.ID, Title: c.Title, Username: c.Username, CanPost: c.CanPost, Problem: c.Problem}, nil
}
