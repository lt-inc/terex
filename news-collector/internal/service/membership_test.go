package service

import (
	"errors"
	"testing"

	"terex/news-collector/internal/domain"
	"terex/news-collector/internal/repository/telegram"
)

func TestCheckMembership(t *testing.T) {
	chans := []domain.Channel{
		{ID: 1, Title: "A", ChatID: "@a", Status: "ok"},
		{ID: 2, Title: "B", ChatID: "-100", Status: "ok"},
		{ID: 3, Title: "dead", ChatID: "@dead", Status: "error"}, // skipped
	}
	in := map[int64]bool{1: true, 2: true}
	res := checkMembership(chans, func(c domain.Channel) (bool, error) { return in[c.ID], nil })
	if !res.All || res.Total != 2 || res.Joined != 2 || res.Uncertain {
		t.Fatalf("all joined: %+v", res)
	}
	if res.Channels[0].Link != "https://t.me/a" || res.Channels[1].Link != "" {
		t.Fatalf("links: %+v", res.Channels)
	}

	in[2] = false
	res = checkMembership(chans, func(c domain.Channel) (bool, error) { return in[c.ID], nil })
	if res.All || res.Joined != 1 || res.Channels[1].Joined {
		t.Fatalf("one missing: %+v", res)
	}

	// 400 from Telegram (unknown user) = not a member, certain; 429 = uncertain.
	res = checkMembership(chans, func(c domain.Channel) (bool, error) {
		if c.ID == 1 {
			return false, &telegram.Error{Code: 400}
		}
		return true, nil
	})
	if res.All || res.Uncertain {
		t.Fatalf("400 must be a definite no: %+v", res)
	}
	res = checkMembership(chans, func(c domain.Channel) (bool, error) {
		if c.ID == 1 {
			return false, &telegram.Error{Code: 429}
		}
		return true, nil
	})
	if res.All || !res.Uncertain {
		t.Fatalf("429 must be uncertain: %+v", res)
	}
	res = checkMembership(chans, func(domain.Channel) (bool, error) { return true, errors.New("network") })
	if res.All || !res.Uncertain || res.Joined != 0 {
		t.Fatalf("errors never count as joined: %+v", res)
	}
}

func TestNoWorkingChannelsIsNeverAll(t *testing.T) {
	if res := checkMembership(nil, nil); res.All {
		t.Fatal("an empty network must not grant FREE+ to everyone")
	}
}

func TestMemberJoined(t *testing.T) {
	yes, no := true, false
	for m, want := range map[string]bool{"creator": true, "administrator": true, "member": true, "left": false, "kicked": false} {
		if (telegram.Member{Status: m}).Joined() != want {
			t.Errorf("%s", m)
		}
	}
	if !(telegram.Member{Status: "restricted", IsMember: &yes}).Joined() || (telegram.Member{Status: "restricted", IsMember: &no}).Joined() || (telegram.Member{Status: "restricted"}).Joined() {
		t.Error("restricted")
	}
}
