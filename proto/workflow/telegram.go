package workflow

import (
	"context"

	"google.golang.org/grpc"
)

// TelegramChatRequest names a channel: @username, a t.me link or the numeric chat id.
type TelegramChatRequest struct {
	Chat string `json:"chat"`
}

// TelegramChat is the channel as the publishing bot sees it. The bot token stays in gpu-be.
type TelegramChat struct {
	Configured bool   `json:"configured"` // gpu-be has TELEGRAM_BOT_TOKEN
	ID         string `json:"id"`         // numeric chat id (-100…)
	Title      string `json:"title"`
	Username   string `json:"username,omitempty"`
	CanPost    bool   `json:"can_post"`
	Problem    string `json:"problem,omitempty"` // why the bot cannot post, for the operator
}

type TelegramGateway interface {
	TelegramChat(context.Context, *TelegramChatRequest) (*TelegramChat, error)
}

type telegramClient struct{ conn grpc.ClientConnInterface }

func NewTelegramGatewayClient(conn grpc.ClientConnInterface) TelegramGateway {
	return &telegramClient{conn}
}
func (c *telegramClient) TelegramChat(ctx context.Context, q *TelegramChatRequest) (*TelegramChat, error) {
	return call[TelegramChatRequest, TelegramChat](ctx, c.conn, "/terex.workflow.v1.TelegramGateway/TelegramChat", q)
}
func RegisterTelegramGatewayServer(reg grpc.ServiceRegistrar, srv TelegramGateway) {
	const s = "terex.workflow.v1.TelegramGateway"
	reg.RegisterService(&grpc.ServiceDesc{ServiceName: s, HandlerType: (*TelegramGateway)(nil), Methods: []grpc.MethodDesc{method(s, "TelegramChat", TelegramGateway.TelegramChat)}, Metadata: "workflow/workflow.proto"}, srv)
}
