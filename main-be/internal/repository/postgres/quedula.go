package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"terex/main-be/internal/domain"
)

func (s *Store) QuedulaConnections(ctx context.Context) ([]domain.QuedulaConnection, error) {
	rows, err := s.pool.Query(ctx, "SELECT owner_id::text,email,issue,synced_at,sealed_key FROM quedula_connections WHERE sealed_key IS NOT NULL ORDER BY email")
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []domain.QuedulaConnection{}
	for rows.Next() {
		var c domain.QuedulaConnection
		var at time.Time
		if err = rows.Scan(&c.Owner, &c.Email, &c.Issue, &at, &c.Key); err != nil {
			return nil, err
		}
		c.SyncedAt = at.UTC().Format(time.RFC3339)
		list = append(list, c)
	}
	return list, rows.Err()
}

func (s *Store) QuedulaKey(ctx context.Context, id, version int64, remote string) (string, []byte, error) {
	var owner string
	var key []byte
	err := s.pool.QueryRow(ctx, `SELECT q.owner_id::text,q.sealed_key FROM accounts a JOIN quedula_connections q ON a.quedula_owner=q.owner_id
 WHERE a.id=$1 AND a.session_version=$2 AND a.platform='tiktok' AND a.remote_account_id=$3 AND a.connection_state='connected' AND q.sealed_key IS NOT NULL`, id, version, remote).Scan(&owner, &key)
	return owner, key, err
}

// compare-and-swap prevents a background sync from resurrecting a removed key.
func (s *Store) SyncQuedula(ctx context.Context, p domain.QuedulaProfile, secret, previous []byte, issue string) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if err = lockTwitch(ctx, tx); err != nil {
		return err
	}
	if previous != nil {
		tag, e := tx.Exec(ctx, `UPDATE quedula_connections SET sealed_key=$2,issue=$3,synced_at=now(),email=$4 WHERE owner_id=$1 AND sealed_key=$5`, p.Owner, secret, issue, p.Email, previous)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return domain.ErrConflict
		}
	} else {
		_, err = tx.Exec(ctx, `INSERT INTO quedula_connections(owner_id,email,sealed_key)VALUES($1,$2,$3)
 ON CONFLICT(owner_id) DO UPDATE SET email=$2,sealed_key=$3,synced_at=now(),issue=''`, p.Owner, p.Email, secret)
		if err != nil {
			return err
		}
	}
	if issue == "temporary" {
		return tx.Commit(ctx)
	}
	ids := []string{}
	for _, a := range p.Accounts {
		if _, e := uuid.Parse(a.ID); e != nil {
			return domain.ErrInvalid
		}
		ids = append(ids, a.ID)
		name := fmt.Sprintf("%s · %s", a.Username, a.ID[:8])
		display := a.Username
		if a.Nickname != "" {
			display = a.Nickname + " (@" + a.Username + ")"
		}
		tag, e := tx.Exec(ctx, `INSERT INTO accounts(platform,name,quedula_owner,remote_account_id,connection_state,credential_ref,connection_checked_at,session_version)
 VALUES('tiktok',$1,$2,$3,'connected',jsonb_build_object('bucket','quedula','object',$3::text,'display_name',$4::text),now(),1)
 ON CONFLICT(remote_account_id) WHERE quedula_owner IS NOT NULL DO UPDATE SET
 name=excluded.name,credential_ref=excluded.credential_ref,connection_state='connected',connection_error=NULL,connection_checked_at=now(),
 session_version=accounts.session_version+CASE WHEN accounts.connection_state<>'connected' THEN 1 ELSE 0 END
 WHERE accounts.quedula_owner=excluded.quedula_owner`, name, p.Owner, a.ID, display)
		if e != nil {
			return e
		}
		if tag.RowsAffected() != 1 {
			return domain.ErrConflict
		}
	}
	_, err = tx.Exec(ctx, `UPDATE accounts SET connection_state='disconnected',connection_error='Канал недоступен через ключ Quedula',session_version=session_version+1,connection_checked_at=now()
 WHERE quedula_owner=$1 AND connection_state<>'disconnected' AND NOT(remote_account_id=ANY($2::text[]))`, p.Owner, ids)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `UPDATE publications p SET status=CASE WHEN p.started_at IS NULL THEN 'scheduled' ELSE 'retry_wait' END,error=NULL,error_code='',next_attempt_at=now()
 FROM accounts a WHERE p.account_id=a.id AND a.quedula_owner=$1 AND a.connection_state='connected' AND p.status='blocked' AND p.error_code='auth_required'`, p.Owner)
	if err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) SetQuedulaVisibility(ctx context.Context, owner string, id int64, visibility string) error {
	tag, err := s.pool.Exec(ctx, `UPDATE accounts SET quedula_visibility=$3 WHERE id=$2 AND quedula_owner=$1 AND platform='tiktok'
 AND EXISTS(SELECT 1 FROM quedula_connections WHERE owner_id=$1 AND sealed_key IS NOT NULL)`, owner, id, visibility)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return domain.ErrNotFound
	}
	return nil
}
