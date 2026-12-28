package main

import (
	"testing"
)

func TestConfigForPublicClient(t *testing.T) {
	t.Setenv("MUSHER_API_URL", "https://test.example.com")

	got := configForPublicClient(t.Context())
	if got != "https://test.example.com" {
		t.Errorf("configForPublicClient() = %q, want %q", got, "https://test.example.com")
	}
}
