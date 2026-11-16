package http

import (
	"net/http"
	"strconv"

	"terex/proto/llmctl"
)

func (a *API) llmOverview(w http.ResponseWriter, r *http.Request) {
	out, err := a.LLM.Overview(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (a *API) saveLLMSettings(w http.ResponseWriter, r *http.Request) {
	var in llmctl.Settings
	if !decode(w, r, &in) {
		return
	}
	out, err := a.LLM.Save(r.Context(), in)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (a *API) llmUsage(w http.ResponseWriter, r *http.Request) {
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil {
		days = 7
	}
	out, err := a.LLM.Usage(r.Context(), days)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (a *API) llmModels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, a.LLM.Models(r.Context()))
}
