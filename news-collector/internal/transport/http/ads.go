package http

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/service"
)

func registerAds(api *http.ServeMux, a *API) {
	api.HandleFunc("GET /api/ads/templates", a.listAdTemplates)
	api.HandleFunc("POST /api/ads/templates", a.saveAdTemplate)
	api.HandleFunc("GET /api/ads/templates/{id}", a.getAdTemplate)
	api.HandleFunc("PATCH /api/ads/templates/{id}", a.saveAdTemplate)
	api.HandleFunc("DELETE /api/ads/templates/{id}", a.deleteAdTemplate)

	api.HandleFunc("POST /api/ads/images", a.uploadAdImage)
	api.HandleFunc("GET /api/ads/images/{id}", a.adImage)
	api.HandleFunc("GET /api/ads/channels/{id}/news", a.adChannelNews)
	api.HandleFunc("GET /api/ads/recipients", a.adRecipients)
	api.HandleFunc("POST /api/ads/preview", a.previewAd)
	api.HandleFunc("POST /api/ads/teasers", a.adTeasers)

	api.HandleFunc("GET /api/ads", a.listAds)
	api.HandleFunc("POST /api/ads", a.createAd)
	api.HandleFunc("GET /api/ads/{id}", a.getAd)
	api.HandleFunc("PATCH /api/ads/{id}", a.editAd)
	api.HandleFunc("POST /api/ads/{id}/send", a.sendAd)
	api.HandleFunc("POST /api/ads/{id}/archive", a.archiveAd)
	api.HandleFunc("POST /api/ads/{id}/restore", a.archiveAd)
	api.HandleFunc("POST /api/ads/{id}/revoke", a.revokeAd)
}

func notFound(w http.ResponseWriter) { write(w, 404, map[string]string{"error": "not found"}) }

// ---- templates ----

func (a *API) listAdTemplates(w http.ResponseWriter, r *http.Request) {
	out, err := a.Svc.ListAdTemplates(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) getAdTemplate(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	out, err := a.Svc.GetAdTemplate(r.Context(), n)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) saveAdTemplate(w http.ResponseWriter, r *http.Request) {
	t := domain.AdTemplate{NewsCount: 4}
	code := 201
	if r.Method == http.MethodPatch {
		n, ok := id(r)
		if !ok {
			notFound(w)
			return
		}
		var err error
		if t, err = a.Svc.GetAdTemplate(r.Context(), n); err != nil {
			a.fail(w, r, err)
			return
		}
		code = 200
	}
	existing := t.ID
	if err := decode(r, &t); err != nil {
		a.badBody(w, err)
		return
	}
	t.ID = existing
	out, err := a.Svc.SaveAdTemplate(r.Context(), t)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, code, out)
}

func (a *API) deleteAdTemplate(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	if err := a.Svc.DeleteAdTemplate(r.Context(), n); err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, map[string]bool{"ok": true})
}

// ---- pictures ----

// maxImageBody fits a 5 MB picture in base64 inside JSON (main-be proxies JSON only).
const maxImageBody = 8 << 20

func (a *API) uploadAdImage(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxImageBody+1))
	if err != nil || len(body) > maxImageBody {
		a.badBody(w, errors.New("the picture is too large"))
		return
	}
	var in struct {
		Data string `json:"data_base64"`
	}
	if err = json.Unmarshal(body, &in); err != nil {
		a.badBody(w, errors.New("request body is not valid JSON"))
		return
	}
	data, err := base64.StdEncoding.DecodeString(in.Data)
	if err != nil {
		a.badBody(w, errors.New("data_base64 is not valid base64"))
		return
	}
	n, err := a.Svc.SaveAdImage(r.Context(), data)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 201, map[string]int64{"id": n})
}

func (a *API) adImage(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	img, err := a.Svc.AdImage(r.Context(), n)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", img.ContentType)
	w.Header().Set("Cache-Control", "private, max-age=86400, immutable")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = w.Write(img.Data)
}

// ---- helpers for the editor ----

func (a *API) adChannelNews(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	out, err := a.Svc.AdChannelNews(r.Context(), n, limit(r, 20, 50))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) adRecipients(w http.ResponseWriter, r *http.Request) {
	out, err := a.Svc.AdRecipients(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) previewAd(w http.ResponseWriter, r *http.Request) {
	var in service.AdInput
	if err := decode(r, &in); err != nil {
		a.badBody(w, err)
		return
	}
	out, err := a.Svc.PreviewAd(r.Context(), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) adTeasers(w http.ResponseWriter, r *http.Request) {
	var in struct {
		TemplateID int64   `json:"template_id"`
		PostIDs    []int64 `json:"post_ids"`
	}
	if err := decode(r, &in); err != nil {
		a.badBody(w, err)
		return
	}
	out, err := a.Svc.GenerateTeasers(r.Context(), in.TemplateID, in.PostIDs)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

// ---- adverts ----

func (a *API) listAds(w http.ResponseWriter, r *http.Request) {
	status := r.URL.Query().Get("status")
	switch status {
	case "", domain.AdActive, domain.AdArchived, domain.AdRevoked:
	default:
		a.badBody(w, errors.New("unknown status"))
		return
	}
	out, err := a.Svc.ListAds(r.Context(), status, limit(r, 200, 1000))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) getAd(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	out, err := a.Svc.GetAd(r.Context(), n)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) createAd(w http.ResponseWriter, r *http.Request) {
	var in service.AdInput
	if err := decode(r, &in); err != nil {
		a.badBody(w, err)
		return
	}
	out, err := a.Svc.CreateAd(r.Context(), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 201, out)
}

func (a *API) editAd(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	var patch service.AdPatch
	if err := decode(r, &patch); err != nil {
		a.badBody(w, err)
		return
	}
	out, err := a.Svc.EditAd(r.Context(), n, patch)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) sendAd(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	var in struct {
		UserID int64 `json:"user_id"`
	}
	if err := decode(r, &in); err != nil {
		a.badBody(w, err)
		return
	}
	if in.UserID <= 0 {
		a.badBody(w, errors.New("choose who receives the post"))
		return
	}
	if err := a.Svc.SendAd(r.Context(), n, in.UserID); err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, map[string]string{"sent_to": strconv.FormatInt(in.UserID, 10)})
}

func (a *API) archiveAd(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	archived := r.URL.Path[len(r.URL.Path)-len("/archive"):] == "/archive"
	out, err := a.Svc.ArchiveAd(r.Context(), n, archived)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) revokeAd(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	out, err := a.Svc.RevokeAd(r.Context(), n)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}
