package http

import (
	"net/http"

	"github.com/go-chi/chi/v5"
)

// POST /accounts/{id}/telegram/connect {chat, expected_version}; /check; /disconnect {expected_version}
func (a *API) telegramConnection(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	var body struct {
		Chat    string `json:"chat"`
		Version int    `json:"expected_version"`
	}
	if r.ContentLength != 0 && !decode(w, r, &body) {
		return
	}
	var err error
	out := any(nil)
	switch chi.URLParam(r, "action") {
	case "connect":
		out, err = a.Telegram.Connect(r.Context(), id, body.Version, body.Chat)
	case "check":
		out, err = a.Telegram.Check(r.Context(), id)
	case "disconnect":
		out, err = a.Telegram.Disconnect(r.Context(), id, body.Version)
	}
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}
