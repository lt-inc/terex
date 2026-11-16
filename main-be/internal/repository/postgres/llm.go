package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"terex/proto/llmctl"
)

// LLMSettings returns the panel's choice for a scope, nil when it was never saved.
func (s *Store) LLMSettings(ctx context.Context, scope string) (*llmctl.Settings, error) {
	var out llmctl.Settings
	var at time.Time
	err := s.pool.QueryRow(ctx, `SELECT provider,openrouter_model,anthropic_model,effort,updated_at FROM llm_settings WHERE scope=$1`, scope).
		Scan(&out.Provider, &out.OpenRouterModel, &out.AnthropicModel, &out.Effort, &at)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	out.UpdatedAt = &at
	return &out, nil
}

func (s *Store) SaveLLMSettings(ctx context.Context, scope string, v llmctl.Settings) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO llm_settings(scope,provider,openrouter_model,anthropic_model,effort,updated_at) VALUES($1,$2,$3,$4,$5,now())
 ON CONFLICT(scope) DO UPDATE SET provider=EXCLUDED.provider,openrouter_model=EXCLUDED.openrouter_model,anthropic_model=EXCLUDED.anthropic_model,effort=EXCLUDED.effort,updated_at=now()`,
		scope, v.Provider, v.OpenRouterModel, v.AnthropicModel, v.Effort)
	return err
}

func (s *Store) InsertLLMUsage(ctx context.Context, records []llmctl.Usage) error {
	rows := make([][]any, 0, len(records))
	for _, u := range records {
		rows = append(rows, []any{u.At, u.Service, u.Operation, u.Provider, u.Model, u.InputTokens, u.OutputTokens, u.CostUSD, u.OK})
	}
	_, err := s.pool.CopyFrom(ctx, pgx.Identifier{"llm_usage"},
		[]string{"at", "service", "operation", "provider", "model", "input_tokens", "output_tokens", "cost_usd", "ok"}, pgx.CopyFromRows(rows))
	return err
}

// LLMUsage aggregates the requests since the given time by UTC day, service, operation, provider and model.
func (s *Store) LLMUsage(ctx context.Context, since time.Time) ([]llmctl.UsageRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT to_char(at AT TIME ZONE 'UTC','YYYY-MM-DD'),service,operation,provider,model,count(*),count(*) FILTER (WHERE NOT ok),
 COALESCE(sum(input_tokens),0)::bigint,COALESCE(sum(output_tokens),0)::bigint,COALESCE(sum(cost_usd),0)::float8,count(cost_usd)
 FROM llm_usage WHERE at>=$1 GROUP BY 1,2,3,4,5 ORDER BY 1,2,3,4,5`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []llmctl.UsageRow{}
	for rows.Next() {
		var r llmctl.UsageRow
		if err := rows.Scan(&r.Day, &r.Service, &r.Operation, &r.Provider, &r.Model, &r.Requests, &r.Failed, &r.InputTokens, &r.OutputTokens, &r.CostUSD, &r.PricedRequests); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// CleanupLLMUsage drops request rows older than the cutoff.
func (s *Store) CleanupLLMUsage(ctx context.Context, before time.Time) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM llm_usage WHERE at<$1`, before)
	return err
}
