package http

import (
	"net/http"
	"strconv"

	"terex/proto/llmctl"
)

// llmScope serves a scope stored in main-be: clips (gpu-be) at /llm, stories (story-engine) at /llm/stories.
func (a *API) llmOverview(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		out, err := a.LLM.Overview(r.Context(), scope)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, out)
	}
}

func (a *API) saveLLMSettings(scope string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in llmctl.Settings
		if !decode(w, r, &in) {
			return
		}
		out, err := a.LLM.Save(r.Context(), scope, in)
		if err != nil {
			fail(w, err)
			return
		}
		writeJSON(w, 200, out)
	}
}

// llmUsage reports every service that writes llm_usage in main-be (gpu-be and story-engine).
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

// llmQuedula* serve the scope quedula, whose settings and usage live in Quedula (naeb-be).
func (a *API) llmQuedula(w http.ResponseWriter, r *http.Request) {
	out, err := a.LLM.QuedulaOverview(r.Context())
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (a *API) saveLLMQuedula(w http.ResponseWriter, r *http.Request) {
	var in llmctl.Settings
	if !decode(w, r, &in) {
		return
	}
	out, err := a.LLM.QuedulaSave(r.Context(), in)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (a *API) llmQuedulaUsage(w http.ResponseWriter, r *http.Request) {
	days, err := strconv.Atoi(r.URL.Query().Get("days"))
	if err != nil {
		days = 7
	}
	out, err := a.LLM.QuedulaUsage(r.Context(), days)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, out)
}

func (a *API) llmModels(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, 200, a.LLM.Models(r.Context()))
}
