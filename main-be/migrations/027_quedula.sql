-- +goose Up
CREATE TABLE quedula_connections (
    owner_id uuid PRIMARY KEY,
    email text NOT NULL,
    sealed_key bytea,
    synced_at timestamptz NOT NULL DEFAULT now(),
    issue text NOT NULL DEFAULT ''
);
ALTER TABLE accounts ADD COLUMN quedula_owner uuid REFERENCES quedula_connections(owner_id);
CREATE UNIQUE INDEX quedula_target ON accounts(remote_account_id) WHERE quedula_owner IS NOT NULL;
-- Never infer a new destination from a mutable nickname. Preserve old IDs for history.
UPDATE accounts SET connection_state='disconnected',credential_ref='{}',bucket=NULL,file_name=NULL,connection_error='Подключите канал через Quedula и выберите его в потоке',session_version=session_version+1
 WHERE platform='tiktok' AND quedula_owner IS NULL;
UPDATE publications SET status='blocked',error_code='legacy_tiktok',error='Старая привязка TikTok удалена. Выберите канал Quedula.'
 WHERE platform='tiktok' AND status IN ('scheduled','retry_wait','queued') AND started_at IS NULL;
-- +goose Down
ALTER TABLE accounts DROP COLUMN quedula_owner;
DROP TABLE quedula_connections;
