package session

import "testing"

func TestNewPublicAPIClient(t *testing.T) {
	c := NewPublicAPIClient("https://api.example.com")
	if c == nil {
		t.Fatal("NewPublicAPIClient returned nil")
	}
}

func TestNewAPIClientNoCredentials(t *testing.T) {
	// Point at an unreachable API and clear any credentials.
	t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")
	t.Setenv("MUSHER_API_KEY", "")

	_, _, err := NewAPIClientFromContext(t.Context())
	if err == nil {
		t.Fatal("expected error when no credentials are available")
	}
}

func TestNewAPIClientWithKey(t *testing.T) {
	t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")
	t.Setenv("MUSHER_API_KEY", "test-key-123")

	source, c, err := NewAPIClientFromContext(t.Context())
	if err != nil {
		t.Fatalf("NewAPIClientFromContext() error = %v", err)
	}

	if c == nil {
		t.Fatal("client is nil")
	}

	if source == "" {
		t.Error("source is empty")
	}
}

func TestRequireAuthNoCredentials(t *testing.T) {
	t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")
	t.Setenv("MUSHER_API_KEY", "")

	_, err := RequireAuthFromContext(t.Context())
	if err == nil {
		t.Fatal("expected error when no credentials are available")
	}
}

func TestRequireAuthWithKey(t *testing.T) {
	t.Setenv("MUSHER_API_URL", "http://127.0.0.1:1")
	t.Setenv("MUSHER_API_KEY", "test-key-123")

	c, err := RequireAuthFromContext(t.Context())
	if err != nil {
		t.Fatalf("RequireAuthFromContext() error = %v", err)
	}

	if c == nil {
		t.Fatal("client is nil")
	}
}
