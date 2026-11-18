package produce

import (
	"strings"
	"testing"

	"terex/story-engine/internal/commons"
	"terex/story-engine/internal/script"
)

func TestCreditsListsEachPictureOnceWithLicense(t *testing.T) {
	img := commons.Image{Title: "File:A.jpg", Author: "Ivan", License: "CC BY-SA 3.0", PageURL: "https://c/A"}
	sc := &script.Script{Title: "T", Description: "D", Sources: []string{"S"}, Hashtags: []string{"#a"}}
	out := Credits(sc, []Asset{{1, img}, {2, img}, {3, commons.Image{Title: "File:B.jpg", License: "Public domain"}}})
	if strings.Count(out, "A.jpg") != 1 {
		t.Fatalf("duplicate credit line:\n%s", out)
	}
	for _, want := range []string{"Ivan", "CC BY-SA 3.0", "Public domain", "Silero", "#a", "Источники"} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %q", want)
		}
	}
}
