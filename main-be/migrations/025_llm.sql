-- +goose Up
-- Runtime LLM switch (panel tab "AI"): the provider/model per scope and one row per LLM request.
CREATE TABLE llm_settings (
    scope TEXT PRIMARY KEY,
    provider TEXT NOT NULL,
    openrouter_model TEXT NOT NULL DEFAULT '',
    anthropic_model TEXT NOT NULL DEFAULT '',
    effort TEXT NOT NULL DEFAULT '',
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE llm_usage (
    id BIGSERIAL PRIMARY KEY,
    at TIMESTAMPTZ NOT NULL,
    service TEXT NOT NULL,
    operation TEXT NOT NULL,
    provider TEXT NOT NULL,
    model TEXT NOT NULL,
    input_tokens BIGINT NOT NULL DEFAULT 0,
    output_tokens BIGINT NOT NULL DEFAULT 0,
    cost_usd DOUBLE PRECISION,
    ok BOOLEAN NOT NULL
);
CREATE INDEX llm_usage_at ON llm_usage(at);

-- +goose Down
DROP TABLE llm_usage;
DROP TABLE llm_settings;
