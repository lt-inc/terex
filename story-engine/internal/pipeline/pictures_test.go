package pipeline

import (
	"context"
	"testing"

	"terex/story-engine/internal/commons"
	"terex/story-engine/internal/wiki"
)

type fakeCommons struct {
	byQuery map[string][]commons.Image
	article []commons.Image
}

func (f fakeCommons) Search(_ context.Context, q string, _ int) ([]commons.Image, error) {
	return f.byQuery[q], nil
}
func (f fakeCommons) ByTitles(context.Context, []string, int) ([]commons.Image, error) {
	return f.article, nil
}

func img(t string) commons.Image {
	return commons.Image{Title: "File:" + t + ".jpg", URL: "http://x/" + t}
}

func TestPickNeverRepeatsAndFillsGaps(t *testing.T) {
	fc := fakeCommons{byQuery: map[string][]commons.Image{
		"a": {img("one"), img("two")},
		"b": {img("one"), img("three")},
		"z": nil,
	}, article: []commons.Image{img("art")}}
	p := &Picker{Commons: fc}
	got, _, err := p.Pick(context.Background(), wiki.Article{}, []Sentence{
		{ImageQueries: []string{"a"}},
		{ImageQueries: []string{"b"}},
		{ImageQueries: []string{"z"}}, // only the article picture is left for it
	})
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for i, g := range got {
		if seen[g.Title] {
			t.Fatalf("picture %q repeated at %d", g.Title, i)
		}
		seen[g.Title] = true
	}
	if got[0].Title != "File:one.jpg" || got[1].Title != "File:three.jpg" || got[2].Title != "File:art.jpg" {
		t.Fatalf("%v %v %v", got[0].Title, got[1].Title, got[2].Title)
	}
}

func TestPickReusesNeighbourWhenNothingFound(t *testing.T) {
	fc := fakeCommons{byQuery: map[string][]commons.Image{"a": {img("one")}}}
	got, _, err := (&Picker{Commons: fc}).Pick(context.Background(), wiki.Article{}, []Sentence{
		{ImageQueries: []string{"a"}}, {ImageQueries: []string{"none"}},
	})
	if err != nil || got[1].Title != got[0].Title {
		t.Fatalf("%v %v", err, got)
	}
}

func TestPickFailsWithoutAnyPicture(t *testing.T) {
	if _, _, err := (&Picker{Commons: fakeCommons{}}).Pick(context.Background(), wiki.Article{}, []Sentence{{ImageQueries: []string{"q"}}}); err == nil {
		t.Fatal("must fail when no sentence has a picture")
	}
}
