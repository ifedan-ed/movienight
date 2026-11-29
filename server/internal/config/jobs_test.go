package config

import "testing"

// SCORES_FILL_SHARE: 70 unless set, 0 turns the fill off, and only a whole
// percentage is taken (no "70%", no fraction, nothing over 100).
func TestScoresFillShare(t *testing.T) {
	with := func(v string) (*Config, error) {
		m := base()
		if v != "" {
			m["SCORES_FILL_SHARE"] = v
		}
		return load(m)
	}
	if c, err := with(""); err != nil || c.ScoresFillShare != 70 {
		t.Fatal("default:", c.ScoresFillShare, err)
	}
	if c, err := with("0"); err != nil || c.ScoresFillShare != 0 {
		t.Fatal("off:", c.ScoresFillShare, err)
	}
	if c, err := with("100"); err != nil || c.ScoresFillShare != 100 {
		t.Fatal("all:", c.ScoresFillShare, err)
	}
	for _, bad := range []string{"70%", "0.7", "101", "-1", "most"} {
		if _, err := with(bad); err == nil {
			t.Errorf("%q loaded", bad)
		}
	}
}
