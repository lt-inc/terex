package http

import (
	"net/http"
	"strconv"

	"terex/news-collector/internal/domain"
)

func (a *API) broadcastCampaign(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id <= 0 {
		a.fail(w, r, domain.ErrInvalid)
		return
	}
	var out domain.CampaignOverview
	if r.Method == http.MethodPut {
		var in domain.BroadcastCampaign
		if err = decode(r, &in); err != nil {
			a.badBody(w, err)
			return
		}
		in.ChannelID = id
		out, err = a.Svc.SaveCampaign(r.Context(), in)
	} else {
		out, err = a.Svc.Campaign(r.Context(), id)
	}
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, http.StatusOK, out)
}
