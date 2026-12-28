package buildinfo

import "testing"

func TestByEdition(t *testing.T) {
	defer func(was string) { Edition = was }(Edition)

	for edition, want := range map[string]string{Full: "long", Slim: "short"} {
		if Edition = edition; ByEdition("long", "short") != want {
			t.Errorf("the %s edition says %q, want %q", edition, ByEdition("long", "short"), want)
		}
	}
}
