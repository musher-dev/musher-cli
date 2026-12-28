package config

import (
	"slices"
	"testing"
)

func TestKeysDescribeEveryDefault(t *testing.T) {
	keys := Keys()

	for _, key := range keys {
		if key.Description == "" {
			t.Errorf("%s has no description", key.Name)
		}
	}

	if len(descriptions) != len(keys) {
		t.Errorf("%d descriptions for %d keys", len(descriptions), len(keys))
	}

	timeout := slices.IndexFunc(keys, func(key Key) bool { return key.Name == "deploy.timeout" })
	want := Key{
		Name: "deploy.timeout", Type: "duration", Default: "15m",
		Description: descriptions["deploy.timeout"], Env: "MUSHER_DEPLOY_TIMEOUT",
	}

	if keys[timeout] != want {
		t.Errorf("key = %+v, want %+v", keys[timeout], want)
	}

	// The variable is the one that Load reads.
	t.Setenv(want.Env, "7m")

	if got := Load().GetString(want.Name); got != "7m" {
		t.Errorf("%s = %q with %s set", want.Name, got, want.Env)
	}
}
