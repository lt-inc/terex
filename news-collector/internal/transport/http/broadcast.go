package http

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/postgres"
	"terex/news-collector/internal/service"
)

func registerBroadcast(api *http.ServeMux, a *API) {
	api.HandleFunc("GET /api/broadcast/userbot", a.userbotStatus)
	api.HandleFunc("PUT /api/broadcast/userbot/participation", a.userbotParticipation)
	api.HandleFunc("PUT /api/broadcast/userbot/proxy", a.userbotProxy)
	api.HandleFunc("GET /api/broadcast/userbot/overview", a.userbotOverview)
	api.HandleFunc("POST /api/broadcast/userbot/slots", a.addUserbotSlot)
	api.HandleFunc("POST /api/broadcast/userbot/login", a.userbotLogin)
	api.HandleFunc("POST /api/broadcast/userbot/code", a.userbotCode)
	api.HandleFunc("POST /api/broadcast/userbot/password", a.userbotPassword)
	api.HandleFunc("POST /api/broadcast/userbot/logout", a.userbotLogout)

	api.HandleFunc("GET /api/broadcast/chats", a.listBroadcastChats)
	api.HandleFunc("POST /api/broadcast/chats", a.saveBroadcastChat)
	api.HandleFunc("POST /api/broadcast/chats/import", a.importBroadcastChats)
	api.HandleFunc("POST /api/broadcast/chats/bulk", a.bulkBroadcastChats)
	api.HandleFunc("GET /api/broadcast/search/{id}", a.chatSearch)
	api.HandleFunc("PUT /api/broadcast/search/{id}", a.chatSearch)
	api.HandleFunc("POST /api/broadcast/search/{id}/run", a.runChatSearch)
	api.HandleFunc("GET /api/broadcast/search/{id}/findings", a.chatFindings)
	api.HandleFunc("POST /api/broadcast/search/{id}/import", a.importChatFindings)
	api.HandleFunc("POST /api/broadcast/search/{id}/review", a.reviewChatFindings)
	api.HandleFunc("PATCH /api/broadcast/chats/{id}", a.saveBroadcastChat)
	api.HandleFunc("DELETE /api/broadcast/chats/{id}", a.deleteBroadcastChat)
	api.HandleFunc("POST /api/broadcast/chats/{id}/restore", a.restoreBroadcastChat)

	api.HandleFunc("GET /api/broadcast/campaigns/{id}", a.broadcastCampaign)
	api.HandleFunc("PUT /api/broadcast/campaigns/{id}", a.broadcastCampaign)
	api.HandleFunc("POST /api/broadcast/runs/pause-all", a.pauseAllRuns)
	api.HandleFunc("GET /api/broadcast/runs", a.listBroadcastRuns)
	api.HandleFunc("POST /api/broadcast/runs", a.createBroadcastRun)
	api.HandleFunc("GET /api/broadcast/runs/{id}", a.getBroadcastRun)
	for _, action := range []string{"pause", "resume", "cancel", "retry", "stop-repeat", "include-new-chats", "fixed-recipients"} {
		api.HandleFunc("POST /api/broadcast/runs/{id}/"+action, a.controlBroadcastRun(action))
	}
}

func userbotSlot(r *http.Request) int {
	if raw := r.URL.Query().Get("slot"); raw != "" {
		slot, _ := strconv.Atoi(raw)
		return slot
	}
	return 1
}

func (a *API) addUserbotSlot(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paused         bool   `json:"paused"`
		Proxy          string `json:"proxy"`
		Session        []byte `json:"session"`
		Phone          string `json:"phone"`
		ExpectedUserID int64  `json:"expected_user_id"`
	}
	if err := decode(r, &in); err != nil {
		a.badBody(w, errors.New("не удалось прочитать файл сессии"))
		return
	}
	if len(in.Session) == 0 && (in.Phone != "" || in.ExpectedUserID != 0) {
		a.badBody(w, errors.New("выберите непустой файл .session"))
		return
	}
	slot, err := a.Svc.AddUserbot(r.Context(), in.Session, in.Phone, in.ExpectedUserID, in.Proxy, in.Paused)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 201, map[string]int{"slot": slot})
}

func (a *API) userbotParticipation(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Paused *bool `json:"paused"`
	}
	if err := decode(r, &in); err != nil || in.Paused == nil || r.URL.Query().Get("slot") == "" {
		a.badBody(w, errors.New("укажите аккаунт и состояние паузы"))
		return
	}
	if err := a.Svc.SetUserbotPaused(r.Context(), userbotSlot(r), *in.Paused); err != nil {
		a.fail(w, r, err)
		return
	}
	a.userbotStatus(w, r)
}

func (a *API) userbotProxy(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Proxy *string `json:"proxy"`
	}
	if err := decode(r, &in); err != nil || in.Proxy == nil || r.URL.Query().Get("slot") == "" {
		a.badBody(w, errors.New("укажите аккаунт и настройку SOCKS5"))
		return
	}
	if err := a.Svc.SetUserbotProxy(r.Context(), userbotSlot(r), *in.Proxy); err != nil {
		a.fail(w, r, err)
		return
	}
	a.userbotStatus(w, r)
}

func (a *API) userbotOverview(w http.ResponseWriter, r *http.Request) {
	out, err := a.Svc.UserbotOverview(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) userbotStatus(w http.ResponseWriter, r *http.Request) {
	write(w, 200, a.Svc.UserbotStatus(userbotSlot(r)))
}

func (a *API) userbotLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Phone string `json:"phone"`
	}
	if err := decode(r, &in); err != nil {
		a.badBody(w, err)
		return
	}
	if err := a.Svc.UserbotStartLogin(r.Context(), userbotSlot(r), in.Phone); err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, a.Svc.UserbotStatus(userbotSlot(r)))
}

func (a *API) userbotCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if err := decode(r, &in); err != nil || strings.TrimSpace(in.Code) == "" {
		a.badBody(w, errors.New("enter the code"))
		return
	}
	if err := a.Svc.UserbotSubmitCode(r.Context(), userbotSlot(r), in.Code); err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, a.Svc.UserbotStatus(userbotSlot(r)))
}

func (a *API) userbotPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if err := decode(r, &in); err != nil || in.Password == "" {
		a.badBody(w, errors.New("enter the password"))
		return
	}
	if err := a.Svc.UserbotSubmitPassword(r.Context(), userbotSlot(r), in.Password); err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, a.Svc.UserbotStatus(userbotSlot(r)))
}

func (a *API) userbotLogout(w http.ResponseWriter, r *http.Request) {
	if err := a.Svc.UserbotLogout(r.Context(), userbotSlot(r)); err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, a.Svc.UserbotStatus(userbotSlot(r)))
}

// ---- chats ----

func (a *API) listBroadcastChats(w http.ResponseWriter, r *http.Request) {
	out, err := a.Svc.ListBroadcastChats(r.Context(), r.URL.Query().Get("blacklisted") == "1")
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) saveBroadcastChat(w http.ResponseWriter, r *http.Request) {
	c := domain.BroadcastChat{Enabled: true, CooldownHours: domain.DefaultBroadcastCooldownHours, ModeratorID: domain.DefaultBroadcastModeratorID}
	code := 201
	if r.Method == http.MethodPatch {
		n, ok := id(r)
		if !ok {
			notFound(w)
			return
		}
		cur, err := a.Svc.ListBroadcastChats(r.Context(), false)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		found := false
		for _, x := range cur {
			if x.ID == n {
				c, found = x, true
				break
			}
		}
		if !found {
			notFound(w)
			return
		}
		code = 200
	}
	existing := c.ID
	if err := decode(r, &c); err != nil {
		a.badBody(w, err)
		return
	}
	c.ID = existing
	out, err := a.Svc.SaveBroadcastChat(r.Context(), c)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, code, out)
}

func (a *API) restoreBroadcastChat(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	if err := a.Svc.RestoreBlacklistedChat(r.Context(), n); err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, map[string]bool{"ok": true})
}

func (a *API) importBroadcastChats(w http.ResponseWriter, r *http.Request) {
	in := struct {
		Text          string   `json:"text"`
		Keywords      []string `json:"keywords"`
		CooldownHours *int     `json:"cooldown_hours"`
		AllChannels   bool     `json:"all_channels"`
		ChannelIDs    []int64  `json:"channel_ids"`
	}{}
	if err := decode(r, &in); err != nil {
		a.badBody(w, err)
		return
	}
	cooldown := domain.DefaultBroadcastCooldownHours
	if in.CooldownHours != nil {
		cooldown = *in.CooldownHours
	}
	out, err := a.Svc.ImportBroadcastChats(r.Context(), in.Text, in.Keywords, cooldown,
		domain.BroadcastChat{AllChannels: in.AllChannels, ChannelIDs: in.ChannelIDs})
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) deleteBroadcastChat(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	if err := a.Svc.DeleteBroadcastChat(r.Context(), n); err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, map[string]bool{"ok": true})
}

func (a *API) bulkBroadcastChats(w http.ResponseWriter, r *http.Request) {
	var in postgres.ChatBulk
	if err := decode(r, &in); err != nil {
		a.badBody(w, err)
		return
	}
	n, err := a.Svc.BulkChatSettings(r.Context(), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, map[string]int64{"updated": n})
}

func (a *API) chatSearch(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	var out service.SearchSettings
	var err error
	if r.Method == http.MethodPut {
		var in postgres.SearchProfile
		if err = decode(r, &in); err != nil {
			a.badBody(w, err)
			return
		}
		in.ChannelID = n
		out, err = a.Svc.SaveChatSearch(r.Context(), in)
	} else {
		out, err = a.Svc.ChatSearchSettings(r.Context(), n)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) runChatSearch(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	out, err := a.Svc.QueueChatSearch(r.Context(), n)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 202, out)
}

func (a *API) chatFindings(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	var offset int
	if raw := r.URL.Query().Get("offset"); raw != "" {
		var err error
		if offset, err = strconv.Atoi(raw); err != nil {
			a.badBody(w, err)
			return
		}
	}
	out, err := a.Svc.ChatFindings(r.Context(), n, offset)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	more := len(out) > 50
	if more {
		out = out[:50]
	}
	write(w, 200, map[string]any{"items": out, "more": more})
}

func (a *API) importChatFindings(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	var in struct {
		Text string `json:"text"`
	}
	if err := decode(r, &in); err != nil {
		a.badBody(w, err)
		return
	}
	created, err := a.Svc.ImportChatFindings(r.Context(), n, in.Text)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, map[string]int{"created": created})
}

func (a *API) reviewChatFindings(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	var in postgres.FindingReview
	if err := decode(r, &in); err != nil {
		a.badBody(w, err)
		return
	}
	if err := a.Svc.ReviewChatFindings(r.Context(), n, in); err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, map[string]bool{"ok": true})
}

// ---- runs ----

func (a *API) pauseAllRuns(w http.ResponseWriter, r *http.Request) {
	n, err := a.Svc.PauseAllBroadcastRuns(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, map[string]int64{"updated": n})
}

func (a *API) listBroadcastRuns(w http.ResponseWriter, r *http.Request) {
	out, err := a.Svc.ListBroadcastRuns(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) createBroadcastRun(w http.ResponseWriter, r *http.Request) {
	var in service.RunInput
	if err := decode(r, &in); err != nil {
		a.badBody(w, err)
		return
	}
	out, err := a.Svc.CreateBroadcastRun(r.Context(), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 201, out)
}

func (a *API) getBroadcastRun(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		notFound(w)
		return
	}
	out, err := a.Svc.GetBroadcastRun(r.Context(), n)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) controlBroadcastRun(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		n, ok := id(r)
		if !ok {
			notFound(w)
			return
		}
		out, err := a.Svc.ControlBroadcastRun(r.Context(), n, action)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		write(w, 200, out)
	}
}
