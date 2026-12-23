package http

import (
	"github.com/go-chi/chi/v5"
	"net/http"
)

func (a *API) quedulaConnections(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	ctx := r.Context()
	var err error
	if owner := chi.URLParam(r, "owner"); owner != "" {
		if r.Method == "PUT" {
			var in struct {
				ID         int64  `json:"account_id"`
				Visibility string `json:"visibility"`
			}
			if !decode(w, r, &in) {
				return
			}
			err = a.Quedula.SetVisibility(ctx, owner, in.ID, in.Visibility)
		} else {
			err = a.Quedula.Refresh(ctx, owner, r.Method == "DELETE")
		}
	} else if r.Method == "POST" {
		var in struct {
			Key string `json:"key"`
		}
		r.Body = http.MaxBytesReader(w, r.Body, 1024)
		if !decode(w, r, &in) {
			return
		}
		err = a.Quedula.Connect(ctx, in.Key)
	}
	if err != nil {
		fail(w, err)
		return
	}
	list, err := a.Quedula.List(ctx)
	if err != nil {
		fail(w, err)
		return
	}
	writeJSON(w, 200, list)
}
