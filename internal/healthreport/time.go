package healthreport

import (
	"encoding/json"
	"strings"
	"time"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// APITime is a timestamp that decodes leniently.
//
// A deploy must never fail because one timestamp arrived in an unexpected
// shape. These values are only ever rendered as ages or omitted, so an
// unparsable input degrades to the zero time rather than to a decode error
// that aborts the whole command.
type APITime struct {
	time.Time
}

// timeLayouts are tried in order when decoding an APITime.
var timeLayouts = []string{
	time.RFC3339Nano,
	time.RFC3339,
	"2006-01-02T15:04:05.999999999",
	"2006-01-02T15:04:05",
}

// UnmarshalJSON decodes an RFC 3339 string, tolerating null, "" and a handful
// of naive-datetime spellings. It never returns an error.
func (t *APITime) UnmarshalJSON(data []byte) error {
	text := strings.Trim(strings.TrimSpace(string(data)), `"`)
	t.Time = time.Time{}

	if text == "" || text == "null" {
		return nil
	}

	for _, layout := range timeLayouts {
		if parsed, err := time.Parse(layout, text); err == nil {
			t.Time = parsed

			break
		}
	}

	return nil
}

// MarshalJSON emits RFC 3339, or null for the zero time.
func (t APITime) MarshalJSON() ([]byte, error) {
	if t.IsZero() {
		return []byte("null"), nil
	}

	out, err := json.Marshal(t.Format(time.RFC3339Nano))
	if err != nil {
		return nil, repoerrors.Errorf("encode timestamp: %w", err)
	}

	return out, nil
}
