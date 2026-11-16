package http

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/service"
)

// ---- panel (/api/site/*, through main-be) ----

func (a *API) listSiteArticles(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	flow, _ := strconv.ParseInt(q.Get("flow_id"), 10, 64)
	status := q.Get("status")
	if status != "" && status != domain.SiteDraft && status != domain.SitePublished && status != domain.SiteRejected {
		a.badBody(w, errors.New("unknown status"))
		return
	}
	out, err := a.Svc.ListSiteArticles(r.Context(), flow, status, limit(r, 50, 200))
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) getSiteArticle(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		write(w, 404, map[string]string{"error": "not found"})
		return
	}
	out, err := a.Svc.GetSiteArticle(r.Context(), n)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) editSiteArticle(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		write(w, 404, map[string]string{"error": "not found"})
		return
	}
	var e service.SiteEdit
	if err := decode(r, &e); err != nil {
		a.badBody(w, err)
		return
	}
	out, err := a.Svc.EditSiteArticle(r.Context(), n, e)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) publishSiteArticle(w http.ResponseWriter, r *http.Request) {
	a.siteAction(w, r, a.Svc.PublishSiteArticle)
}

func (a *API) rejectSiteArticle(w http.ResponseWriter, r *http.Request) {
	a.siteAction(w, r, a.Svc.RejectSiteArticle)
}

func (a *API) siteAction(w http.ResponseWriter, r *http.Request, fn func(context.Context, int64) (domain.SiteArticle, error)) {
	n, ok := id(r)
	if !ok {
		write(w, 404, map[string]string{"error": "not found"})
		return
	}
	out, err := fn(r.Context(), n)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

func (a *API) generateSite(w http.ResponseWriter, r *http.Request) {
	n, ok := id(r)
	if !ok {
		write(w, 404, map[string]string{"error": "not found"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	out, err := a.Svc.GenerateSiteNow(ctx, n)
	if err != nil {
		a.fail(w, r, err)
		return
	}
	write(w, 200, out)
}

// ---- public website (/public/site/*, read-only, published pages only) ----

var publicSlug = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,119}$`)

func siteRoutes(a *API) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /public/site/sections", func(w http.ResponseWriter, r *http.Request) {
		out, err := a.Svc.SiteSections(r.Context())
		if err != nil {
			a.fail(w, r, err)
			return
		}
		write(w, 200, out)
	})
	mux.HandleFunc("GET /public/site/articles", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		section, tag := q.Get("section"), strings.TrimSpace(q.Get("tag"))
		if section != "" && !publicSlug.MatchString(section) {
			write(w, 404, map[string]string{"error": "not found"})
			return
		}
		var before *time.Time
		if raw := q.Get("before"); raw != "" {
			t, err := time.Parse(time.RFC3339Nano, raw)
			if err != nil {
				a.badBody(w, errors.New("before must be an RFC 3339 time"))
				return
			}
			before = &t
		}
		out, err := a.Svc.SiteList(r.Context(), section, tag, before, limit(r, 20, 100))
		if err != nil {
			a.fail(w, r, err)
			return
		}
		write(w, 200, out)
	})
	mux.HandleFunc("GET /public/site/articles/{slug}", func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		if !publicSlug.MatchString(slug) {
			write(w, 404, map[string]string{"error": "not found"})
			return
		}
		page, related, err := a.Svc.SitePage(r.Context(), slug)
		if err != nil {
			a.fail(w, r, err)
			return
		}
		write(w, 200, map[string]any{"article": page, "related": related})
	})
	mux.HandleFunc("GET /public/site/sitemap", func(w http.ResponseWriter, r *http.Request) {
		out, err := a.Svc.SiteSitemap(r.Context())
		if err != nil {
			a.fail(w, r, err)
			return
		}
		write(w, 200, out)
	})
	mux.HandleFunc("GET /public/site/images/{id}", func(w http.ResponseWriter, r *http.Request) {
		n, ok := id(r)
		if !ok {
			http.NotFound(w, r)
			return
		}
		img, err := a.Svc.SiteImage(r.Context(), n)
		if err != nil {
			if errors.Is(err, domain.ErrNotFound) {
				http.NotFound(w, r)
				return
			}
			a.fail(w, r, err)
			return
		}
		w.Header().Set("Content-Type", img.ContentType)
		w.Header().Set("Cache-Control", "public, max-age=2592000, immutable")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		_, _ = w.Write(img.Data)
	})
	return mux
}
