package cache

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestPruneRemovesLeastRecentlyUsedFirst(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	write := func(dir, name string, size int, age time.Duration) string {
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
			t.Fatal(err)
		}
		at := time.Now().Add(-age)
		_ = os.Chtimes(p, at, at)
		return p
	}
	old := write(a, "old.jpg", 400, 3*time.Hour)
	used := write(a, "used.jpg", 400, 2*time.Hour)
	fresh := write(b, "fresh.wav", 400, time.Hour)
	Touch(used) // read from the cache just now: must outlive "fresh"

	kept, freed, err := Prune(800, a, b, filepath.Join(a, "missing"))
	if err != nil || kept != 800 || freed != 400 {
		t.Fatalf("kept %d freed %d err %v", kept, freed, err)
	}
	for p, want := range map[string]bool{old: false, used: true, fresh: true} {
		if _, err := os.Stat(p); (err == nil) != want {
			t.Fatalf("%s exists=%v, want %v", p, err == nil, want)
		}
	}
	if _, freed, _ := Prune(800, a, b); freed != 0 {
		t.Fatal("already within the limit")
	}
}
