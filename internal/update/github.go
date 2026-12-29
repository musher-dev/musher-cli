package update

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/transport"
)

const (
	apiHost     = "api.github.com"
	releasesURL = "https://" + apiHost + "/repos/" + repoSlug + "/releases"

	// What is read of each answer. An archive has about 22 MB, and an old program has to
	// be able to take a release that is larger than its own.
	maxList      = 16 << 20
	maxChecksums = 1 << 20
	maxArchive   = 256 << 20

	maxRedirects = 10
)

// gitHub reads the releases of this repository. It tries nothing again: somebody is waiting,
// or the next command looks again.
type gitHub struct {
	http  *http.Client
	token string
}

func newGitHub(via http.RoundTripper, token string) *gitHub {
	return &gitHub{http: &http.Client{Transport: via, CheckRedirect: checkRedirect}, token: token}
}

// directly is the way out that the environment sets: its proxy and its certificates.
func directly() (http.RoundTripper, error) {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		return nil, repoerrors.Errorf("default transport type %T is not *http.Transport", http.DefaultTransport)
	}

	via := base.Clone()
	via.TLSClientConfig = transport.TLS()

	return via, nil
}

// checkRedirect follows GitHub to where it keeps files, and nowhere else. It has moved them
// between hosts of githubusercontent.com before, and a program that is installed cannot learn
// a new name, so all of those will do. net/http gives the token to none of them.
func checkRedirect(next *http.Request, before []*http.Request) error {
	if len(before) >= maxRedirects {
		return repoerrors.Errorf("stopped after %d redirects", maxRedirects)
	}

	host := next.URL.Host
	if next.URL.Scheme != "https" || host != apiHost && host != "github.com" && !strings.HasSuffix(host, ".githubusercontent.com") {
		return repoerrors.Errorf("refused to follow a redirect to %s://%s", next.URL.Scheme, host)
	}

	return nil
}

// releases are the newest 30, which is what GitHub answers when nobody asks for more. A
// repository that is not found has none.
func (g *gitHub) releases(ctx context.Context) ([]published, error) {
	content, err := g.get(ctx, releasesURL, "application/vnd.github+json", maxList)

	var refused *refusal
	if errors.As(err, &refused) && refused.status == http.StatusNotFound {
		return nil, nil
	}

	if err != nil {
		return nil, err
	}

	var list []published
	if err := json.Unmarshal(content, &list); err != nil {
		return nil, repoerrors.Errorf("read the list of releases: %w", err)
	}

	return list, nil
}

// tagged is the release with a tag, or ErrNotFound. The list would show it only while it is new.
func (g *gitHub) tagged(ctx context.Context, tag string) (*published, error) {
	content, err := g.get(ctx, releasesURL+"/tags/"+url.PathEscape(tag), "application/vnd.github+json", maxList)

	var refused *refusal
	if errors.As(err, &refused) && refused.status == http.StatusNotFound {
		return nil, ErrNotFound
	}

	if err != nil {
		return nil, err
	}

	var found published
	if err := json.Unmarshal(content, &found); err != nil {
		return nil, repoerrors.Errorf("read the release: %w", err)
	}

	return &found, nil
}

func (g *gitHub) file(ctx context.Context, id, limit int64) ([]byte, error) {
	return g.get(ctx, releasesURL+"/assets/"+strconv.FormatInt(id, 10), "application/octet-stream", limit)
}

func (g *gitHub) get(ctx context.Context, address, accept string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, http.NoBody)
	if err != nil {
		return nil, repoerrors.Errorf("make a request: %w", err)
	}

	req.Header.Set("Accept", accept)
	req.Header.Set("User-Agent", transport.UserAgent(transport.Musher))
	req.Header.Set("X-Github-Api-Version", "2022-11-28")

	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}

	resp, err := g.http.Do(req)
	if err != nil {
		// The address of a file carries a signature that lets anybody read it.
		var failed *url.Error
		if errors.As(err, &failed) {
			failed.URL, _, _ = strings.Cut(failed.URL, "?")
		}

		return nil, repoerrors.Errorf("ask GitHub: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, refusalOf(resp)
	}

	if resp.ContentLength > limit {
		return nil, tooLarge(limit)
	}

	content, err := readAtMost(resp.Body, limit)
	if err != nil {
		return nil, repoerrors.Errorf("read %s: %w", address, err)
	}

	return content, nil
}

// refusal is an answer that is not the one asked for.
type refusal struct {
	status int
	text   string
}

func (r *refusal) Error() string { return r.text }

func refusalOf(resp *http.Response) *refusal {
	var said struct {
		Message string `json:"message"`
	}

	// What says no more than its status, such as a proxy's page, is told by that.
	body, err := io.ReadAll(io.LimitReader(resp.Body, transport.MaxErrorBody))
	if err != nil || json.Unmarshal(body, &said) != nil || said.Message == "" {
		said.Message = http.StatusText(resp.StatusCode)
	}

	from := *resp.Request.URL
	from.RawQuery = ""

	return &refusal{
		status: resp.StatusCode,
		text:   fmt.Sprintf("GET %s: %d %s%s", from.String(), resp.StatusCode, said.Message, whenAgain(resp)),
	}
}

// whenAgain says how long a rate limit lasts, or nothing.
func whenAgain(resp *http.Response) string {
	if resp.StatusCode != http.StatusForbidden && resp.StatusCode != http.StatusTooManyRequests {
		return ""
	}

	if resp.Header.Get("X-Ratelimit-Remaining") == "0" {
		reset, err := strconv.ParseInt(resp.Header.Get("X-Ratelimit-Reset"), 10, 64)
		if left := time.Until(time.Unix(reset, 0)).Round(time.Second); err == nil && left > 0 {
			return fmt.Sprintf(" [rate reset in %s]", left)
		}
	}

	if after, err := time.ParseDuration(resp.Header.Get("Retry-After") + "s"); err == nil && after > 0 {
		return fmt.Sprintf(" [retry after %s]", after)
	}

	return ""
}

func readAtMost(from io.Reader, limit int64) ([]byte, error) {
	content, err := io.ReadAll(io.LimitReader(from, limit+1))
	if err != nil {
		return nil, repoerrors.Errorf("read to the end: %w", err)
	}

	if int64(len(content)) > limit {
		return nil, tooLarge(limit)
	}

	return content, nil
}

func tooLarge(limit int64) error { return repoerrors.Errorf("it is larger than %d bytes", limit) }
