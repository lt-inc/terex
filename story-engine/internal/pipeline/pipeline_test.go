package pipeline

import (
	"strings"
	"testing"
)

const article = "Белорусская наступательная операция проводилась с 23 июня по 29 августа 1944 года с целью разгрома немецких войск на территории Беларуси. Операция названа в честь генерала П. И. Багратиона."

func TestQuoteInArticle(t *testing.T) {
	cases := []struct {
		q    string
		want bool
	}{
		{"проводилась с 23 июня по 29 августа 1944 года", true},
		{"ПРОВОДИЛАСЬ с 23 июня по 29 августа 1944 года!", true},
		{"операция названа в честь генерала П. И. Багратиона", true},
		{"с 23 июня по 29 августа 1944 года… в честь генерала П. И. Багратиона", true},
		{"операция продолжалась три недели и закончилась в июле", false},
		{"с 23 июня по 29 августа 1944 года… в честь генерала Кутузова", false},
		{"", false},
		{"да", false},
	}
	for _, c := range cases {
		if got := QuoteInArticle(c.q, article); got != c.want {
			t.Errorf("%q: got %v want %v", c.q, got, c.want)
		}
	}
}

func TestValidate(t *testing.T) {
	d := Draft{Title: "T"}
	for i := 0; i < 8; i++ {
		d.Sentences = append(d.Sentences, Sentence{Text: "a", TTSText: "а"})
	}
	if err := d.validate(); err != nil {
		t.Fatal(err)
	}
	d.Sentences[3].TTSText = "в 1944 году"
	if err := d.validate(); err == nil || !strings.Contains(err.Error(), "digits") {
		t.Fatalf("digits in tts_text must be rejected: %v", err)
	}
	d.Sentences = d.Sentences[:5]
	if d.validate() == nil {
		t.Fatal("too short")
	}
}

func TestAcceptable(t *testing.T) {
	ok := CheckResult{Kept: make([]Sentence, 11), Dropped: []string{"x", "y"}}
	if !ok.Acceptable(13) {
		t.Fatal("2 of 13 dropped is fine")
	}
	bad := CheckResult{Kept: make([]Sentence, 9), Dropped: []string{"a", "b", "c", "d"}}
	if bad.Acceptable(13) {
		t.Fatal("4 of 13 dropped is too many")
	}
}
