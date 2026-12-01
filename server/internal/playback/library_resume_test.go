package playback

import "testing"

func TestResumeWorth(t *testing.T) {
	for _, c := range []struct {
		resume, duration float64
		want             bool
	}{{0, 1300, false}, {29, 1300, false}, {30, 1300, true}, {695, 1342, true}, {1280, 1342, false}, {600, 0, true}} {
		if got := ResumeWorth(c.resume, c.duration); got != c.want {
			t.Errorf("ResumeWorth(%v, %v) = %v", c.resume, c.duration, got)
		}
	}
}
