package script

import "testing"

func TestValidate(t *testing.T) {
	ok := func() *Script {
		s := &Script{Title: "T"}
		for i := 0; i < 3; i++ {
			s.Sentences = append(s.Sentences, Sentence{Text: "a", Visual: Visual{Query: "q"}})
		}
		return s
	}
	if err := ok().Validate(); err != nil {
		t.Fatal(err)
	}
	s := ok()
	s.Sentences[1].Visual = Visual{}
	if s.Validate() == nil {
		t.Fatal("missing visual must fail")
	}
	s = ok()
	s.Sentences = s.Sentences[:2]
	if s.Validate() == nil {
		t.Fatal("too short must fail")
	}
	s = ok()
	if s.Validate(); s.Voice != "xenia" {
		t.Fatal("default voice")
	}
	if got := (Sentence{Text: "1944", TTSText: "тысяча девятьсот сорок четвёртый"}).Spoken(); got == "1944" {
		t.Fatal("tts_text must win")
	}
}
