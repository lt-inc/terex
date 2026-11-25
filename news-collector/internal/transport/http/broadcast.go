package http

import (
	"errors"
	"net/http"
	"strings"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/service"
)

func registerBroadcast(api *http.ServeMux, a *API) {
	api.HandleFunc("GET /api/broadcast/userbot", a.userbotStatus)
	api.HandleFunc("POST /api/broadcast/userbot/login", a.userbotLogin)
	api.HandleFunc("POST /api/broadcast/userbot/code", a.userbotCode)
	api.HandleFunc("POST /api/broadcast/userbot/password", a.userbotPassword)
	api.HandleFunc("POST /api/broadcast/userbot/logout", a.userbotLogout)

	api.HandleFunc("GET /api/broadcast/chats", a.listBroadcastChats)
	api.HandleFunc("POST /api/broadcast/chats", a.saveBroadcastChat)
	api.HandleFunc("POST /api/broadcast/chats/import", a.importBroadcastChats)
	api.HandleFunc("PATCH /api/broadcast/chats/{id}", a.saveBroadcastChat)
	api.HandleFunc("DELETE /api/broadcast/chats/{id}", a.deleteBroadcastChat)

	api.HandleFunc("GET /api/broadcast/runs", a.listBroadcastRuns)
	api.HandleFunc("POST /api/broadcast/runs", a.createBroadcastRun)
	api.HandleFunc("GET /api/broadcast/runs/{id}", a.getBroadcastRun)
	for _, action := range []string{"pause", "resume", "cancel", "retry"} {
		api.HandleFunc("POST /api/broadcast/runs/{id}/"+action, a.controlBroadcastRun(action))
	}
}

func (a *API) userbotStatus(w http.ResponseWriter, _ *http.Request) {
	write(w, 200, a.Svc.UserbotStatus())
}

func (a *API) userbotLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Phone string `json:"phone"`
	}
	if err := decode(r, &in); err != nil {
		a.badBody(w, err)
		return
	}
	if err := a.Svc.UserbotStartLogin(r.Context(), in.Phone); err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, a.Svc.UserbotStatus())
}

func (a *API) userbotCode(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Code string `json:"code"`
	}
	if err := decode(r, &in); err != nil || strings.TrimSpace(in.Code) == "" {
		a.badBody(w, errors.New("enter the code"))
		return
	}
	if err := a.Svc.UserbotSubmitCode(r.Context(), in.Code); err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, a.Svc.UserbotStatus())
}

func (a *API) userbotPassword(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Password string `json:"password"`
	}
	if err := decode(r, &in); err != nil || in.Password == "" {
		a.badBody(w, errors.New("enter the password"))
		return
	}
	if err := a.Svc.UserbotSubmitPassword(r.Context(), in.Password); err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, a.Svc.UserbotStatus())
}

func (a *API) userbotLogout(w http.ResponseWriter, r *http.Request) {
	if err := a.Svc.UserbotLogout(r.Context()); err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, a.Svc.UserbotStatus())
}

// ---- chats ----

func (a *API) listBroadcastChats(w http.ResponseWriter, r *http.Request) {
	out, err := a.Svc.ListBroadcastChats(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) saveBroadcastChat(w http.ResponseWriter, r *http.Request) {
	c := domain.BroadcastChat{Enabled: true, CooldownHours: 24}
	code := 201
	if r.Method == http.MethodPatch {
		n, ok := id(r)
		if !ok {
			notFound(w)
			return
		}
		cur, err := a.Svc.ListBroadcastChats(r.Context())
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

func (a *API) importBroadcastChats(w http.ResponseWriter, r *http.Request) {
	in := struct {
		Text          string   `json:"text"`
		Keywords      []string `json:"keywords"`
		CooldownHours *int     `json:"cooldown_hours"`
	}{}
	if err := decode(r, &in); err != nil {
		a.badBody(w, err)
		return
	}
	cooldown := 24
	if in.CooldownHours != nil {
		cooldown = *in.CooldownHours
	}
	out, err := a.Svc.ImportBroadcastChats(r.Context(), in.Text, in.Keywords, cooldown)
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

// ---- runs ----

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
