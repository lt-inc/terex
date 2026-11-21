package http

import "net/http"

// POST /accounts/{id}/telegram/check: re-read the channel and the shared bot's rights.
func (a *API) telegramCheck(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(w, r)
	if !ok {
		return
	}
	out, err := a.Telegram.Check(r.Context(), id)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}

// POST /accounts/telegram/ensure {chat}: the publication account of a channel from the
// "Telegram-каналы" list, created on first use (YouTube flows pick channels there).
func (a *API) telegramEnsure(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Chat string `json:"chat"`
	}
	if !decode(w, r, &body) {
		return
	}
	out, err := a.Telegram.Ensure(r.Context(), body.Chat)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}
