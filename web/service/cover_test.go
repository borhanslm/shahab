package service

import (
	"testing"
	"time"
)

func TestFastCoversLeavesOutTheSlowAndTheBroken(t *testing.T) {
	ms := map[string]int{"a": 100, "b": 130, "c": 400, "d": 0, "e": 120}
	var all []coverSite
	for _, n := range []string{"a", "b", "c", "d", "e"} {
		all = append(all, cover(n))
	}
	got := fastCovers(all, func(s coverSite) (time.Duration, bool) {
		return time.Duration(ms[s.sni]) * time.Millisecond, ms[s.sni] > 0
	})
	if len(got) != 3 || got[0].sni != "a" || got[1].sni != "e" || got[2].sni != "b" {
		t.Errorf("kept %v", got)
	}
	if got := fastCovers(all, func(coverSite) (time.Duration, bool) { return 0, false }); len(got) != 0 {
		t.Errorf("with nothing answering it kept %v", got)
	}
}
