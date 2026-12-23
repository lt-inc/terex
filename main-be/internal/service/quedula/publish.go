package quedula

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	w "terex/proto/workflow"
)

type schedule struct {
	ID      string `json:"id"`
	Account string `json:"account_id"`
	Status  string `json:"status"`
}

func (s *Service) publish(parent context.Context, cmd w.Command) {
	ctx, cancel := context.WithTimeout(parent, 14*time.Minute)
	defer cancel()
	lease, err := s.flow.Claim(ctx, &w.ClaimRequest{Command: cmd, WorkerID: "quedula"})
	if err != nil || lease == nil || !lease.Granted || lease.Publication == nil {
		return
	}
	p := lease.Publication
	q := w.LeaseRequest{AttemptID: lease.AttemptID, LeaseToken: lease.LeaseToken, ExpectedVersion: lease.ExpectedVersion}
	cp := p.Checkpoint
	fail := func(state, code, message string, retry bool) {
		_, _ = s.flow.Fail(ctx, &w.FailRequest{LeaseRequest: q, State: state, Code: code, Message: message, Retryable: retry, RetryAfterSeconds: 60})
	}
	finish := func(state string) {
		cp.State = state
		_, _ = s.flow.Complete(ctx, &w.CompleteRequest{LeaseRequest: q, Checkpoint: cp})
	}
	persist := func() bool {
		result, e := s.flow.Checkpoint(ctx, &w.CheckpointRequest{LeaseRequest: q, Checkpoint: cp})
		return e == nil && result.Accepted
	}
	if p.Provider != "tiktok" || p.CredentialRef.Bucket != "quedula" || p.CredentialRef.Object != p.RemoteAccountID {
		fail("blocked", "auth_required", "Подключите канал Quedula", false)
		return
	}
	owner, secret, err := s.repo.QuedulaKey(ctx, p.AccountID, p.SessionVersion, p.RemoteAccountID)
	if err != nil {
		fail("blocked", "auth_required", "Проверьте подключение Quedula", false)
		return
	}
	raw, err := s.vault.Open(nil, nil, secret, []byte(owner))
	if err != nil {
		fail("blocked", "auth_required", "Замените ключ Quedula", false)
		return
	}
	key := string(raw)
	cancelling := p.State == "cancel_pending"
	go func() {
		ticker := time.NewTicker(10 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				permit, e := s.flow.Renew(ctx, &q)
				if e != nil || !permit.Allowed || (!permit.CanPublish && !cancelling) {
					cancel()
					return
				}
			}
		}
	}()
	problem := func(e error) {
		var code rejection
		if errors.As(e, &code) {
			switch code {
			case 401, 403:
				fail("blocked", "auth_required", "Обновите ключ Quedula", false)
				return
			case 404:
				if cp.FinalRequestStarted {
					fail("needs_attention", "upload_unknown", "Задание недоступно в Quedula. Повторная отправка остановлена", false)
					return
				}
				fallthrough
			case 400, 402, 409, 413, 422:
				fail("blocked", "quedula_rejected", "Quedula отклонила запрос. Проверьте канал, тариф, видео и видимость. "+e.Error(), false)
				return
			}
		}
		if cp.FinalRequestStarted {
			finish("processing")
			return
		}
		fail("retry_wait", "quedula_unavailable", "Quedula временно недоступна", true)
	}
	// The request id survives process restarts and cancellation (which bumps
	// publication version). Once the intent is saved, only lookup is permitted.
	var result schedule
	if cp.FinalRequestStarted && cp.RemoteID == "" {
		idem, ok := strings.CutPrefix(cp.SessionURI, "quedula:")
		if !ok {
			fail("needs_attention", "upload_unknown", "Проверьте предыдущую отправку", false)
			return
		}
		err = s.call(ctx, key, "GET", "/requests/"+idem, "", nil, &result)
		if err == rejection(404) {
			fail("needs_attention", "upload_unknown", "Нет подтверждения от Quedula. Повторная отправка остановлена", false)
			return
		}
		if err != nil {
			problem(err)
			return
		}
		if result.Account != p.RemoteAccountID {
			fail("needs_attention", "upload_unknown", "Проверьте назначение в Quedula", false)
			return
		}
		cp.RemoteID = result.ID
	}
	if cancelling && cp.RemoteID == "" {
		finish("cancelled")
		return
	}
	if cp.RemoteID == "" {
		privacy := map[string]string{"public": "PUBLIC_TO_EVERYONE", "private": "SELF_ONLY"}[p.Visibility]
		// Whole-video jobs (YouTube sources, Stories and batch uploads) skip
		// renderworker. Verify the exact leased object before giving Quedula its URL.
		if privacy != "" && (p.MediaSHA256 == "" || p.MediaSizeBytes <= 0) && s.gateway != nil {
			proof, e := s.gateway.VerifyPublicationMedia(ctx, &w.VerifyPublicationMediaRequest{Media: p.Media})
			if e != nil || proof == nil {
				fail("retry_wait", "media_verification", "Не удалось проверить файл перед отправкой в Quedula", true)
				return
			}
			if (p.MediaSHA256 != "" && proof.SHA256 != p.MediaSHA256) || (p.MediaSizeBytes > 0 && proof.SizeBytes != p.MediaSizeBytes) {
				fail("blocked", "media_changed", "Файл отличается от утверждённой версии", false)
				return
			}
			p.MediaSHA256, p.MediaSizeBytes = proof.SHA256, proof.SizeBytes
		}
		if privacy == "" || len(p.MediaSHA256) != 64 || p.MediaSizeBytes <= 0 {
			fail("blocked", "quedula_invalid", "Проверьте видимость и контрольную сумму ролика", false)
			return
		}
		url, e := s.gpu.PresignGet(ctx, p.Media.Bucket, p.Media.Object)
		if e != nil {
			problem(e)
			return
		}
		var video struct {
			ID string `json:"id"`
		}
		e = s.call(ctx, key, "POST", "/videos", "", map[string]any{"url": url, "sha256": p.MediaSHA256, "size": p.MediaSizeBytes, "account_id": p.RemoteAccountID}, &video)
		if e != nil {
			problem(e)
			return
		}
		if _, e = uuid.Parse(video.ID); e != nil {
			problem(e)
			return
		}
		permit, e := s.flow.Renew(ctx, &q)
		if e != nil || !permit.Allowed || !permit.CanPublish {
			return
		}
		now := time.Now().UTC()
		idem := fmt.Sprintf("terex-%d-%d-%d", p.PublicationID, p.RevisionID, q.ExpectedVersion)
		cp.State = "publishing"
		cp.UploadCompletedAt = &now
		cp.FinalRequestStarted = true
		cp.SessionURI = "quedula:" + idem
		if !persist() {
			return
		}
		e = s.call(ctx, key, "POST", "/schedules", idem, map[string]any{"video_id": video.ID, "account_id": p.RemoteAccountID, "caption": p.Metadata.Caption, "privacy_level": privacy}, &result)
		if e != nil {
			var code rejection
			if errors.As(e, &code) && (code == 400 || code == 401 || code == 402 || code == 403 || code == 422 || code == 429) {
				cp.FinalRequestStarted = false
				cp.SessionURI = ""
				if !persist() {
					return
				}
			}
			problem(e)
			return
		}
		if result.Account != p.RemoteAccountID {
			fail("needs_attention", "upload_unknown", "Проверьте назначение в Quedula", false)
			return
		}
		cp.RemoteID = result.ID
	}
	if _, err = uuid.Parse(cp.RemoteID); err != nil {
		fail("needs_attention", "upload_unknown", "Некорректный идентификатор Quedula", false)
		return
	}
	cp.State = "processing"
	if !persist() {
		return
	}
	path := "/schedules/" + cp.RemoteID
	if cancelling {
		e := s.call(ctx, key, "DELETE", path, "", nil, nil)
		if e == nil {
			finish("cancelled")
			return
		}
		if e != rejection(409) {
			problem(e)
			return
		}
	}
	if result.Status == "" || cancelling {
		err = s.call(ctx, key, "GET", path+"/status", "", nil, &result)
		if err != nil {
			problem(err)
			return
		}
	}
	switch result.Status {
	case "published":
		now := time.Now().UTC()
		cp.VerifiedAt = &now
		cp.ProcessingCompletedAt = &now
		finish("published")
	case "cancelled":
		finish("cancelled")
	case "pending", "publishing":
		finish("processing")
	case "failed":
		cp.FinalRequestStarted = false
		if !persist() {
			return
		}
		fail("failed", "quedula_failed", "Quedula сообщила об ошибке публикации", false)
	default:
		fail("needs_attention", "quedula_review", "Проверьте статус публикации в Quedula", false)
	}
}
