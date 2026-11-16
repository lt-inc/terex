package workflow

import (
	"context"

	"google.golang.org/grpc"

	"terex/proto/llmctl"
)

type LLMSettingsRequest struct {
	Scope string `json:"scope"`
}

// LLMSettingsResponse: Settings is nil when the panel never changed the scope (env defaults apply).
type LLMSettingsResponse struct {
	Settings *llmctl.Settings `json:"settings"`
}

type LLMUsageBatch struct {
	Records []llmctl.Usage `json:"records"`
}

type LLMStatusRequest struct{}

// LLMControl is served by main-be: gpu-be reads the panel's provider/model and reports its usage.
type LLMControl interface {
	LLMSettings(context.Context, *LLMSettingsRequest) (*LLMSettingsResponse, error)
	RecordLLMUsage(context.Context, *LLMUsageBatch) (*Result, error)
}

// LLMGateway is served by gpu-be: which keys it has, its env defaults and the OpenRouter key's spend.
type LLMGateway interface {
	LLMStatus(context.Context, *LLMStatusRequest) (*llmctl.Status, error)
}

type llmControlClient struct{ conn grpc.ClientConnInterface }

func NewLLMControlClient(conn grpc.ClientConnInterface) LLMControl { return &llmControlClient{conn} }
func (c *llmControlClient) LLMSettings(ctx context.Context, q *LLMSettingsRequest) (*LLMSettingsResponse, error) {
	return call[LLMSettingsRequest, LLMSettingsResponse](ctx, c.conn, "/terex.workflow.v1.LLMControl/LLMSettings", q)
}
func (c *llmControlClient) RecordLLMUsage(ctx context.Context, q *LLMUsageBatch) (*Result, error) {
	return call[LLMUsageBatch, Result](ctx, c.conn, "/terex.workflow.v1.LLMControl/RecordLLMUsage", q)
}
func RegisterLLMControlServer(reg grpc.ServiceRegistrar, srv LLMControl) {
	const s = "terex.workflow.v1.LLMControl"
	reg.RegisterService(&grpc.ServiceDesc{ServiceName: s, HandlerType: (*LLMControl)(nil), Methods: []grpc.MethodDesc{
		method(s, "LLMSettings", LLMControl.LLMSettings), method(s, "RecordLLMUsage", LLMControl.RecordLLMUsage),
	}, Metadata: "workflow/workflow.proto"}, srv)
}

type llmGatewayClient struct{ conn grpc.ClientConnInterface }

func NewLLMGatewayClient(conn grpc.ClientConnInterface) LLMGateway { return &llmGatewayClient{conn} }
func (c *llmGatewayClient) LLMStatus(ctx context.Context, q *LLMStatusRequest) (*llmctl.Status, error) {
	return call[LLMStatusRequest, llmctl.Status](ctx, c.conn, "/terex.workflow.v1.LLMGateway/LLMStatus", q)
}
func RegisterLLMGatewayServer(reg grpc.ServiceRegistrar, srv LLMGateway) {
	const s = "terex.workflow.v1.LLMGateway"
	reg.RegisterService(&grpc.ServiceDesc{ServiceName: s, HandlerType: (*LLMGateway)(nil), Methods: []grpc.MethodDesc{
		method(s, "LLMStatus", LLMGateway.LLMStatus),
	}, Metadata: "workflow/workflow.proto"}, srv)
}
