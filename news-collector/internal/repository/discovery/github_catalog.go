package discovery

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode"

	"terex/news-collector/internal/domain"
)

const githubAPI = "https://api.github.com"

var githubRepositoryName = regexp.MustCompile(`^[a-zA-Z0-9-]+/[a-zA-Z0-9_.-]+$`)
var errGitHubRateLimited = errors.New("GitHub catalog API rate limited")

type GitHubCatalog struct {
	URL     string
	License string
	Entries []domain.CatalogEntry
}

type githubCatalogRepo struct {
	Name     string `json:"full_name"`
	Archived bool   `json:"archived"`
	Fork     bool   `json:"fork"`
	Private  bool   `json:"private"`
	License  struct {
		ID string `json:"spdx_id"`
	} `json:"license"`
}

func GitHubCatalogQueries(topic string) []string {
	queries := []string{
		"telegram groups list in:name,description",
		"telegram чаты список in:name,description,readme",
	}
	topic = catalogText(strings.Map(func(r rune) rune {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			return ' '
		}
		return unicode.ToLower(r)
	}, topic), 70)
	if topic != "" {
		queries = append(queries, `telegram "`+topic+`" in:name,description,readme`)
	}
	return queries
}

// DiscoverGitHubCatalogs imports README links and source metadata from public
// repositories. There is no placement-permission input on this path.
func DiscoverGitHubCatalogs(ctx context.Context, client *http.Client, queries []string, page int) ([]GitHubCatalog, error) {
	c := *client
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	seen := map[string]bool{}
	var catalogs []GitHubCatalog
	var failure error
	for i, query := range queries {
		resultPage := page
		if i >= 2 {
			// A rotating topic should always start with GitHub's best matches.
			resultPage = 1
		}
		q := url.Values{
			"q":        {query + " is:public archived:false fork:false"},
			"per_page": {"12"},
			"page":     {strconv.Itoa(resultPage)},
		}
		var result struct {
			Items []githubCatalogRepo `json:"items"`
		}
		if err := githubCatalogGet(ctx, &c, "/search/repositories?"+q.Encode(), &result); err != nil {
			return catalogs, errors.Join(failure, err)
		}
		for i, repo := range result.Items {
			if i >= 12 {
				break
			}
			name := strings.ToLower(repo.Name)
			if seen[name] || repo.Private || repo.Archived || repo.Fork || !validCatalogRepository(repo) {
				continue
			}
			seen[name] = true
			catalog, err := githubReadmeCatalog(ctx, &c, repo)
			if err != nil {
				if errors.Is(err, errGitHubRateLimited) || ctx.Err() != nil {
					return catalogs, errors.Join(failure, err)
				}
				if failure == nil {
					failure = err
				}
				continue
			}
			if len(catalog.Entries) >= 3 && len(catalog.Entries) <= 20000 {
				catalogs = append(catalogs, catalog)
			}
		}
	}
	return catalogs, failure
}

func validCatalogRepository(repo githubCatalogRepo) bool {
	if !githubRepositoryName.MatchString(repo.Name) || strings.HasSuffix(repo.Name, "/.") || strings.HasSuffix(repo.Name, "/..") {
		return false
	}
	switch repo.License.ID {
	case "MIT", "Apache-2.0", "CC0-1.0", "CC-BY-4.0":
		return true
	}
	return false
}

func githubReadmeCatalog(ctx context.Context, c *http.Client, repo githubCatalogRepo) (GitHubCatalog, error) {
	var readme struct {
		Name     string `json:"name"`
		Content  string `json:"content"`
		Encoding string `json:"encoding"`
	}
	if err := githubCatalogGet(ctx, c, "/repos/"+repo.Name+"/readme", &readme); err != nil {
		return GitHubCatalog{}, err
	}
	if readme.Encoding != "base64" || !strings.HasSuffix(strings.ToLower(readme.Name), ".md") {
		return GitHubCatalog{}, nil
	}
	body, err := base64.StdEncoding.DecodeString(readme.Content)
	if err != nil {
		return GitHubCatalog{}, errors.New("invalid GitHub README encoding")
	}
	source := CatalogSource{URL: "https://github.com/" + strings.ToLower(repo.Name), Format: "markdown"}
	rows, _, err := parseCatalog(body, source.Format)
	if err != nil {
		return GitHubCatalog{}, err
	}
	return GitHubCatalog{
		URL: source.URL, License: repo.License.ID, Entries: makeSnapshot(rows, nil, source, source.URL).Entries,
	}, nil
}

func githubCatalogGet(ctx context.Context, client *http.Client, path string, out any) error {
	u, err := url.Parse(githubAPI + path)
	if err != nil {
		return err
	}
	body, err := catalogGet(ctx, client, u)
	if err != nil {
		var status catalogHTTPError
		if errors.As(err, &status) {
			switch int(status) {
			case http.StatusNotFound, http.StatusUnavailableForLegalReasons:
				return nil
			case http.StatusForbidden, http.StatusTooManyRequests:
				return fmt.Errorf("%w: %d", errGitHubRateLimited, status)
			}
		}
		return err
	}
	return json.Unmarshal(body, out)
}
