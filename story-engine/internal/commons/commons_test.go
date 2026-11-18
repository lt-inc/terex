package commons

import "testing"

func TestAllowed(t *testing.T) {
	yes := []string{"Public domain", "CC BY-SA 4.0", "CC BY 2.0", "CC0", "PD-old-70", "Attribution"}
	no := []string{"", "CC BY-NC 4.0", "CC BY-ND 2.0", "Fair use", "CC BY-NC-SA 3.0", "Copyrighted free use"}
	for _, l := range yes {
		if !Allowed(l) {
			t.Errorf("%q should be allowed", l)
		}
	}
	for _, l := range no {
		if Allowed(l) {
			t.Errorf("%q must be rejected", l)
		}
	}
}

func TestClean(t *testing.T) {
	if got := clean(`<a href="x">Ivan &amp; Co</a>  <b>1944</b>`); got != "Ivan & Co 1944" {
		t.Fatal(got)
	}
}

func TestSmallURL(t *testing.T) {
	i := Image{URL: "https://upload.wikimedia.org/wikipedia/commons/thumb/a/ab/X.jpg/1280px-X.jpg"}
	if got := i.SmallURL(); got != "https://upload.wikimedia.org/wikipedia/commons/thumb/a/ab/X.jpg/330px-X.jpg" {
		t.Fatal(got)
	}
	orig := Image{URL: "https://upload.wikimedia.org/wikipedia/commons/a/ab/X.jpg"}
	if orig.SmallURL() != orig.URL {
		t.Fatal("an original must be left alone")
	}
}
