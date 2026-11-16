package http

import (
	"net/http"
	"strconv"

	"terex/proto/llmctl"
)

func (a *API) llmOverview(w http.ResponseWriter, r *http.Request) {
	out, err := a.Svc.LLMOverview(r.Context())
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) saveLLMSettings(w http.ResponseWriter, r *http.Request) {
	var in llmctl.Settings
	if err := decode(r, &in); err != nil {
		a.badBody(w, err)
		return
	}
	out, err := a.Svc.SaveLLMSettings(r.Context(), in)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) llmUsage(w http.ResponseWriter, r *http.Request) {
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil {
		days = 7
	}
	out, err := a.Svc.LLMUsage(r.Context(), days)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}
