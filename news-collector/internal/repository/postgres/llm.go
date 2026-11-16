package postgres

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"terex/proto/llmctl"
)

// llmMigration: the panel's provider/model choice (one row, scope "news") and one row per LLM request.
const llmMigration = `
CREATE TABLE IF NOT EXISTS news_collector.llm_settings(
 scope text PRIMARY KEY, provider text NOT NULL, openrouter_model text NOT NULL DEFAULT '', anthropic_model text NOT NULL DEFAULT '',
 effort text NOT NULL DEFAULT '', updated_at timestamptz NOT NULL DEFAULT now());
CREATE TABLE IF NOT EXISTS news_collector.llm_usage(
 id bigserial PRIMARY KEY, at timestamptz NOT NULL, operation text NOT NULL, provider text NOT NULL, model text NOT NULL,
 input_tokens bigint NOT NULL DEFAULT 0, output_tokens bigint NOT NULL DEFAULT 0, cost_usd double precision, ok boolean NOT NULL);
CREATE INDEX IF NOT EXISTS news_llm_usage_at ON news_collector.llm_usage(at);
`

// LLMSettings returns the panel's choice, nil when it was never saved.
func (s *Store) LLMSettings(ctx context.Context) (*llmctl.Settings, error) {
	var out llmctl.Settings
	var at time.Time
	err := s.pool.QueryRow(ctx, `SELECT provider,openrouter_model,anthropic_model,effort,updated_at FROM news_collector.llm_settings WHERE scope=$1`, llmctl.ScopeNews).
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

func (s *Store) SaveLLMSettings(ctx context.Context, v llmctl.Settings) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.llm_settings(scope,provider,openrouter_model,anthropic_model,effort,updated_at) VALUES($1,$2,$3,$4,$5,now())
 ON CONFLICT(scope) DO UPDATE SET provider=EXCLUDED.provider,openrouter_model=EXCLUDED.openrouter_model,anthropic_model=EXCLUDED.anthropic_model,effort=EXCLUDED.effort,updated_at=now()`,
		llmctl.ScopeNews, v.Provider, v.OpenRouterModel, v.AnthropicModel, v.Effort)
	return err
}

func (s *Store) InsertLLMUsage(ctx context.Context, u llmctl.Usage) error {
	_, err := s.pool.Exec(ctx, `INSERT INTO news_collector.llm_usage(at,operation,provider,model,input_tokens,output_tokens,cost_usd,ok) VALUES($1,$2,$3,$4,$5,$6,$7,$8)`,
		u.At, u.Operation, u.Provider, u.Model, u.InputTokens, u.OutputTokens, u.CostUSD, u.OK)
	return err
}

// LLMUsage aggregates the requests since the given time by UTC day, operation, provider and model.
func (s *Store) LLMUsage(ctx context.Context, since time.Time) ([]llmctl.UsageRow, error) {
	rows, err := s.pool.Query(ctx, `SELECT to_char(at AT TIME ZONE 'UTC','YYYY-MM-DD'),operation,provider,model,count(*),count(*) FILTER (WHERE NOT ok),
 COALESCE(sum(input_tokens),0)::bigint,COALESCE(sum(output_tokens),0)::bigint,COALESCE(sum(cost_usd),0)::float8,count(cost_usd)
 FROM news_collector.llm_usage WHERE at>=$1 GROUP BY 1,2,3,4 ORDER BY 1,2,3,4`, since)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []llmctl.UsageRow{}
	for rows.Next() {
		r := llmctl.UsageRow{Service: "news-collector"}
		if err := rows.Scan(&r.Day, &r.Operation, &r.Provider, &r.Model, &r.Requests, &r.Failed, &r.InputTokens, &r.OutputTokens, &r.CostUSD, &r.PricedRequests); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) CleanupLLMUsage(ctx context.Context, before time.Time) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM news_collector.llm_usage WHERE at<$1`, before)
	return err
}
