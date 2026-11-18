package wiki

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchNormalisesFileNamespaceAndSkipsNonPictures(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("titles") != "Тема" {
			t.Errorf("titles = %q", r.URL.Query().Get("titles"))
		}
		w.Write([]byte(`{"query":{"pages":[{"title":"Тема","extract":"Текст статьи","fullurl":"https://ru.wikipedia.org/wiki/Тема",
			"images":[{"title":"Файл:Фото 1.jpg"},{"title":"Файл:Схема.svg"},{"title":"Файл:Звук.ogg"},{"title":"File:Photo 2.PNG"}]}]}}`))
	}))
	defer s.Close()
	c := New("ru")
	c.BaseURL = s.URL
	a, err := c.Fetch(context.Background(), "Тема")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(a.Images, "|"); got != "File:Фото 1.jpg|File:Photo 2.PNG" {
		t.Fatalf("images = %s", got)
	}
	if a.URL == "" || a.Extract != "Текст статьи" {
		t.Fatalf("%+v", a)
	}
}

func TestFetchMissingArticle(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"query":{"pages":[{"title":"Нет","missing":true}]}}`))
	}))
	defer s.Close()
	c := New("ru")
	c.BaseURL = s.URL
	if _, err := c.Fetch(context.Background(), "Нет"); err == nil {
		t.Fatal("a missing article must be an error")
	}
}

func TestCategoryMembersAddsLocalisedPrefix(t *testing.T) {
	var asked string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = r.URL.Query().Get("cmtitle")
		w.Write([]byte(`{"query":{"categorymembers":[{"title":"A"},{"title":"B"}]}}`))
	}))
	defer s.Close()
	c := New("ru")
	c.BaseURL = s.URL
	m, err := c.CategoryMembers(context.Background(), "Операции", 10)
	if err != nil || len(m) != 2 || asked != "Категория:Операции" {
		t.Fatalf("%v %v %q", err, m, asked)
	}
}
