package relay

import (
	"net/url"
	"strings"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// ParseBase reads the address of a relay: https, with a path, and with nothing that
// says who asks. The error never has the address, which may hold what it should not.
func ParseBase(address string) (base string, err error) {
	address = strings.TrimSpace(address)

	parsed, err := url.Parse(address)
	if err != nil || parsed.Host == "" && parsed.Scheme == "https" || parsed.Scheme == "" {
		return "", repoerrors.Errorf("is not a URL")
	}

	path := strings.TrimRight(parsed.EscapedPath(), "/")

	switch {
	case parsed.Scheme != "https":
		return "", repoerrors.Errorf("must use https")
	case parsed.User != nil:
		return "", repoerrors.Errorf("must not carry credentials")
	case strings.ContainsAny(address, "?#"):
		return "", repoerrors.Errorf("must have no query or fragment")
	case path == "":
		return "", repoerrors.Errorf("must have a path, as in the address that Musher gives")
	}

	return "https://" + parsed.Host + path, nil
}
