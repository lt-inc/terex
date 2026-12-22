package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

func reconcileTikTokDispatchTx(ctx context.Context, tx pgx.Tx, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE publications SET status='on_hold',auto_hold=TRUE,policy_hold_reason='missed_tiktok_slot',error_code='missed_tiktok_slot',error='TikTok: назначенное время пропущено более чем на 30 минут' WHERE platform='tiktok' AND status='scheduled' AND started_at IS NULL AND publish_at<$1::timestamptz-interval '30 minutes' AND EXISTS(SELECT 1 FROM accounts a WHERE a.id=publications.account_id AND a.session_version>0 AND a.credential_ref->>'bucket'='quedula')`, now)
	return err
}
