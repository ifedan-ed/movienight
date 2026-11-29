package main

import (
	"testing"

	"movienight/server/internal/clients"
	"movienight/server/internal/testbase"
)

// The scores fill is scheduled with an MDBList key and a share above 0, and
// left out otherwise.
func TestTheScoresFillIsScheduledOnlyWithAKeyAndAShare(t *testing.T) {
	pool, kv := testbase.Conns(t)
	scheduled := func(set map[string]string) bool {
		env := testbase.BaseEnv(t)
		for k, v := range set {
			env[k] = v
		}
		cfg := env.Config(t)
		for _, j := range schedule(cfg, build(cfg, pool, kv, clients.NewSet(cfg, kv, quiet), quiet), quiet) {
			if j.Name == "scores-fill" {
				return true
			}
		}
		return false
	}
	if !scheduled(map[string]string{"MDBLIST_API_KEY": "k"}) {
		t.Error("not scheduled with a key and the default share")
	}
	if !scheduled(map[string]string{"MDBLIST_API_KEY": "k", "CATALOG_ENABLED": "false"}) {
		t.Error("not scheduled without a catalog (it fills the other phases)")
	}
	if scheduled(map[string]string{"MDBLIST_API_KEY": "k", "SCORES_FILL_SHARE": "0"}) {
		t.Error("scheduled with a share of 0")
	}
	if scheduled(nil) {
		t.Error("scheduled without an MDBList key")
	}
}
