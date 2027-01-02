package agent

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/config"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/testutil"
	"github.com/musher-dev/musher-cli/internal/testutil/authtest"
)

const (
	specPath = authtest.AgentsPath + "/mine/spec"

	sentTo = "to Musher, which keeps a copy for the members of your organization to read"
)

// specOffice is the part of the platform that keeps specs, as platform-api has it.
type specOffice struct {
	kept []string
	// got are the documents that arrived, taken or not.
	got []string
	// isMoved says that a person moved the spec into Musher.
	isMoved bool
	// isPerson says that the caller is no agent.
	isPerson bool
	// refuses answers a document in place of all that, when its status is not 0.
	refuses struct {
		status int
		body   string
		header map[string]string
	}
}

// takesSpecs turns specs on.
func takesSpecs(fake *authtest.AgentPlatform) *specOffice {
	office := &specOffice{}

	fake.Serves[specPath] = func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Document *string `json:"document"`
		}

		decoder := json.NewDecoder(r.Body)
		decoder.DisallowUnknownFields()

		if err := decoder.Decode(&body); err != nil || body.Document == nil || r.Method != http.MethodPut {
			problem(w, http.StatusUnprocessableEntity, "validation-error")

			return
		}

		text := *body.Document
		office.got = append(office.got, text)

		switch {
		case office.isPerson:
			problem(w, http.StatusForbidden, "forbidden")
		case text == "":
			problem(w, http.StatusUnprocessableEntity, "spec-document-invalid")
		case office.refuses.status != 0:
			for name, value := range office.refuses.header {
				w.Header().Set(name, value)
			}

			w.WriteHeader(office.refuses.status)
			fmt.Fprint(w, office.refuses.body)
		default:
			isNew := len(office.kept) == 0 || office.kept[len(office.kept)-1] != text
			if isNew {
				office.kept = append(office.kept, text)
			}

			fmt.Fprintf(w, `{"revision": %d, "isNew": %t}`, len(office.kept), isNew)
		}
	}

	// A test that says itself what Musher keeps is believed.
	if _, isSaid := fake.Answers[ownSpecPath]; isSaid {
		return office
	}

	fake.Serves[ownSpecPath] = func(w http.ResponseWriter, _ *http.Request) {
		home := "AGENT_DOCUMENT"
		if office.isMoved {
			home = client.SpecManagedByMusher
		}

		if len(office.kept) == 0 {
			fmt.Fprint(w, `{"managedBy": null, "spec": null}`)

			return
		}

		digest := sha256.Sum256([]byte(office.kept[len(office.kept)-1]))
		fmt.Fprintf(w, `{"managedBy": %q, "spec": {"revision": %d, "sha256": %q}}`, home, len(office.kept), hex.EncodeToString(digest[:]))
	}

	return office
}

func problem(w http.ResponseWriter, status int, slug string) {
	w.WriteHeader(status)
	fmt.Fprintf(w, `{"type": "https://api.musher.dev/errors/%s", "status": %d}`, slug, status)
}

func rewriteSpec(t *testing.T, text string) {
	t.Helper()
	testutil.WriteTree(t, ".", map[string]string{".musher/agent.yaml": text})
}

// TestALinkSendsTheSpecOnce goes through what the agent's days bring: a first link, a
// restart, a change of nothing but a comment, and a restart again.
func TestALinkSendsTheSpecOnce(t *testing.T) {
	// The bytes are the file's: its line ends, its comments and its letters.
	odd := "# Bältö <&> \u2028\r\n" + strings.ReplaceAll(baltoSpec, "\n", "\r\n")

	fake := newLinkPlatform(t, odd)
	office := takesSpecs(fake)

	stderr, err := approve(t, fake)
	if err != nil || strings.Count(stderr, "Sent the spec, revision 1") != 1 {
		t.Fatalf("stderr = %q, %v", stderr, err)
	}

	for _, step := range []struct {
		text string
		says string
		kept int
	}{{odd, "", 1}, {odd + "# more\n", "Sent the spec, revision 2", 2}, {odd + "# more\n", "", 2}} {
		rewriteSpec(t, step.text)

		_, stderr, err = run(t, fake, "agent", "link", "--once")
		if err != nil || len(office.kept) != step.kept || strings.Contains(stderr, "Sent the spec") != (step.says != "") || !strings.Contains(stderr, step.says) {
			t.Errorf("stderr = %q, %v, with %d kept, want %q", stderr, err, len(office.kept), step.says)
		}
	}

	if office.kept[0] != odd || len(office.got) != 2 {
		t.Errorf("Musher got %q", office.got)
	}

	wantReports(t, fake, 4)
}

// TestALinkWithTheAgentsKey: the key may not read what Musher has, so the text goes there
// each time, and a person hears of it only when it is new.
func TestALinkWithTheAgentsKey(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)
	office := takesSpecs(fake)

	t.Setenv("MUSHER_API_KEY", "mush_the-agents-own")

	for _, isNew := range []bool{true, false} {
		_, stderr, err := run(t, fake, "agent", "link", "--once")
		if err != nil || strings.Contains(stderr, "Sent the spec, revision 1") != isNew {
			t.Errorf("stderr = %q, %v", stderr, err)
		}
	}

	if len(office.kept) != 1 || office.kept[0] != baltoSpec {
		t.Errorf("Musher keeps %q", office.kept)
	}
}

// TestAPersonsKeySendsNothingOfTheSpec holds both commands to it.
func TestAPersonsKeySendsNothingOfTheSpec(t *testing.T) {
	fake := newStartPlatform(t, keepsWhatItGot)
	office := takesSpecs(fake)
	office.isPerson = true

	t.Setenv("MUSHER_API_KEY", "mush_of-a-person")

	const why = "The spec was not sent, because this credential is not the agent's own"

	_, stderr, err := run(t, fake, "agent", "link", "--once")
	if err != nil || strings.Count(stderr, why) != 1 {
		t.Errorf("link: stderr = %q, %v", stderr, err)
	}

	stderr, err = begin(t, nil)
	if err != nil || strings.Count(stderr, why) != 1 || strings.Contains(stderr, sentTo) {
		t.Errorf("run: stderr = %q, %v", stderr, err)
	}

	if strings.Join(office.got, "") != "" {
		t.Errorf("it sent %q", office.got)
	}
}

// TestNoAnswerAboutTheSpecEndsALink: the reports go out all the same.
func TestNoAnswerAboutTheSpecEndsALink(t *testing.T) {
	const secret = "hunter2-canary"

	fake := newLinkPlatform(t, baltoSpec+"  charter: "+secret+"\n")
	fake.SignIn(t)
	office := takesSpecs(fake)

	for name, test := range map[string]struct {
		status int
		slug   string
		says   string
	}{
		"turned off":   {404, "not-found", ""},
		"another slug": {409, "agent-slug-mismatch", "not the one Musher knows this agent by"},
		"too large":    {413, "request-body-too-large", "larger than Musher keeps"},
		"not valid":    {422, "spec-document-invalid", "ERR_UNKNOWN_FIELD at .musher/agent.yaml:7:5"},
		"too often":    {429, "rate-limit-exceeded", "Musher asked for 2m0s before another try"},
		"trouble":      {500, "internal-error", "has trouble now"},
	} {
		t.Run(name, func(t *testing.T) {
			office.refuses.status = test.status
			office.refuses.header = map[string]string{"Retry-After": "120"}
			office.refuses.body = fmt.Sprintf(`{"type": "https://api.musher.dev/errors/%s", "status": %d, "title": %q, "detail": %q,
				"errors": [{"code": "ERR_UNKNOWN_FIELD", "pointer": "/spec/profile/title/%s", "message": %q}]}`,
				test.slug, test.status, secret, secret, secret, secret)

			_, stderr, err := run(t, fake, "agent", "link", "--once")
			if err != nil || !strings.Contains(stderr, test.says) || !strings.Contains(stderr, "Musher took the report") {
				t.Errorf("stderr = %q, %v", stderr, err)
			}

			if strings.Contains(stderr, "did not take the spec") != (test.says != "") {
				t.Errorf("stderr = %q", stderr)
			}

			clitest.WantNone(t, stderr, secret)
		})
	}
}

// TestAMusherThatDoesNotKnowExpertise: one on specifications before 2.21.0 refuses the whole
// spec, at the profile and without the field's name. The expertise is not asked for as a title.
func TestAMusherThatDoesNotKnowExpertise(t *testing.T) {
	fake := newLinkPlatform(t, strings.Replace(baltoSpec, "title: Looks after the platform", "expertise: Site reliability engineering", 1))
	office := takesSpecs(fake)
	office.refuses.status = http.StatusUnprocessableEntity
	office.refuses.body = `{"type": "https://api.musher.dev/errors/spec-document-invalid", "status": 422,
		"errors": [{"code": "ERR_UNKNOWN_FIELD", "pointer": "/spec/profile"}]}`

	stderr, err := approve(t, fake)
	if err != nil || fake.Link().Has("agent_title") {
		t.Errorf("asked with %v, %v", fake.Link(), err)
	}

	for _, says := range []string{
		"Read .musher/agent.yaml: Balto (expertise: Site reliability engineering)",
		"Musher did not take the spec: it does not know spec.profile.expertise yet. Nothing is wrong with the spec",
		"Musher took the report",
	} {
		if !strings.Contains(stderr, says) {
			t.Errorf("stderr = %q, want %q", stderr, says)
		}
	}

	if len(office.kept) != 0 {
		t.Errorf("Musher keeps %q", office.kept)
	}
}

// TestASpecKeptInMusherStopsNothing: both commands say it once, and go on as if the file had
// been taken.
func TestASpecKeptInMusherStopsNothing(t *testing.T) {
	const kept = "This agent's spec is kept in Musher now, so Musher kept nothing of .musher/agent.yaml. The agent here still runs with that file. " +
		"To start it from the spec in Musher, run 'musher agent run balto --from-musher'"

	locked := func(office *specOffice) {
		office.refuses.status = http.StatusConflict
		office.refuses.body = `{"type": "https://api.musher.dev/errors/management-locked", "status": 409, "detail": "canary", "managedBy": "MUSHER"}`
	}

	for name, key := range map[string]string{"signed in": "", "with a key": "mush_the-agents-own"} {
		t.Run(name, func(t *testing.T) {
			fake := newStartPlatform(t, keepsWhatItGot)
			t.Setenv("MUSHER_API_KEY", key)

			if key == "" {
				fake.SignIn(t)
			}

			locked(takesSpecs(fake))

			for _, format := range []string{"", "--json"} {
				stdout, stderr, err := run(t, fake, append([]string{"agent", "link", "--once"}, strings.Fields(format)...)...)
				if err != nil || stdout != "" || strings.Contains(stderr, kept) != (format == "") || strings.Contains(stderr, "canary") {
					t.Errorf("link %s: %q, %q, %v", format, stdout, stderr, err)
				}
			}

			wantReports(t, fake, 2)

			stderr, err := begin(t, nil)
			if err != nil || strings.Count(stderr, kept) != 1 || strings.Contains(stderr, "did not take") || strings.Contains(stderr, "canary") {
				t.Errorf("run: %q, %v", stderr, err)
			}

			wantConnected(t, stderr, connected)
			wantFile(t, "briefing", "Balto never deploys.")
		})
	}
}

// TestTheFileOfAMovedSpec is still the same as the spec in Musher, right after the move. Each
// start says where the original is now, and the file stays here.
func TestTheFileOfAMovedSpec(t *testing.T) {
	fake := newStartPlatform(t, keepsWhatItGot)
	fake.SignIn(t)

	office := takesSpecs(fake)

	if stderr, err := begin(t, nil); err != nil || !strings.Contains(stderr, "Sent the spec, revision 1") {
		t.Fatalf("before the move: %q, %v", stderr, err)
	}

	office.isMoved = true
	sent := len(office.got)

	for range 2 {
		stderr, err := begin(t, nil)
		if err != nil || strings.Count(stderr, "run 'musher agent run balto --from-musher'") != 1 {
			t.Errorf("after the move: %q, %v", stderr, err)
		}
	}

	if len(office.got) != sent {
		t.Errorf("it sent %q", office.got[sent:])
	}
}

// TestAKeptSpecIsNotSentAgain in the same run, however many reports follow.
func TestAKeptSpecIsNotSentAgain(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)
	office := takesSpecs(fake)
	office.refuses.status = http.StatusConflict
	office.refuses.body = `{"type": "https://api.musher.dev/errors/management-locked", "status": 409}`

	t.Setenv("MUSHER_API_KEY", "mush_the-agents-own")

	spec, err := readAgentSpec("musher agent link", "", "nothing was sent")
	if err != nil {
		t.Fatal(err)
	}

	out, _, said := clitest.Writer(false, false)
	ctx := config.WithContext(out.WithContext(t.Context()), config.LoadWithOverrides(config.Overrides{}))
	reporter := &agentReporter{signIn: kit.SignedIn}
	sending := newSpecToSend(spec.Agent, spec.File, nil)

	sending.first(ctx, reporter, out, false)

	got := len(office.got)
	send := sending.after(reporter, func(line string) { t.Errorf("it said %q", line) })

	for range 3 {
		if _, err := send(ctx, &healthreport.AgentHealthReport{}); err != nil {
			t.Fatal(err)
		}
	}

	if len(office.got) != got || strings.Count(said.String(), "is kept in Musher now") != 1 {
		t.Errorf("it sent %d more, and said %q", len(office.got)-got, said)
	}

	wantReports(t, fake, 3)
}

// TestASpecThatWaitsGoesOutAfterAReport is a link that meets trouble, and says
// so once, when it lasts.
func TestASpecThatWaitsGoesOutAfterAReport(t *testing.T) {
	fake := newLinkPlatform(t, baltoSpec)
	office := takesSpecs(fake)

	t.Setenv("MUSHER_API_KEY", "mush_the-agents-own")

	spec, err := readAgentSpec("musher agent link", "", "nothing was sent")
	if err != nil {
		t.Fatal(err)
	}

	out, _, said := clitest.Writer(false, false)
	ctx := config.WithContext(out.WithContext(t.Context()), config.LoadWithOverrides(config.Overrides{}))
	reporter := &agentReporter{signIn: kit.SignedIn}
	sending := newSpecToSend(spec.Agent, spec.File, nil)
	office.refuses.status = http.StatusServiceUnavailable

	sending.first(ctx, reporter, out, false)

	var later []string

	send := sending.after(reporter, func(line string) { later = append(later, line) })
	report := func(isDue bool) {
		t.Helper()

		if isDue {
			sending.notBefore = time.Now()
		}

		if _, err := send(ctx, &healthreport.AgentHealthReport{}); err != nil {
			t.Fatal(err)
		}
	}

	if wait := time.Until(sending.notBefore); wait < specPause/2 {
		t.Errorf("it waits %v", wait)
	}

	// Not due yet, and then the same trouble again.
	before := len(office.got)

	report(false)

	if len(office.got) != before {
		t.Error("it did not wait")
	}

	report(true)
	report(true)

	office.refuses.status = 0

	report(true)
	report(true)

	if said.Len() != 0 || len(later) != 2 || !strings.Contains(later[0], "has trouble now") || later[1] != "Sent the spec, revision 1" || len(office.kept) != 1 {
		t.Errorf("it said %q and then %q, and Musher keeps %d", said, later, len(office.kept))
	}
}

// TestALinkKnowsTheAgentByItsSlug: a new name on either side makes no other agent of it.
func TestALinkKnowsTheAgentByItsSlug(t *testing.T) {
	baldur := func(slug string) string {
		return authtest.PageOf(`{"id": "agent-1", "displayName": "Baldur", "slug": ` + slug + `, "isCaller": true, "connections": []}`)
	}

	for slug, same := range map[string]bool{`"balto"`: true, `"baldur"`: false, `null`: false} {
		t.Run(slug, func(t *testing.T) {
			fake := newLinkPlatform(t, baltoSpec)
			fake.SignIn(t)
			fake.Answers[authtest.AgentsPath] = baldur(slug)

			_, stderr, err := run(t, fake, "agent", "link", "--once")
			if same {
				if err != nil || strings.Contains(stderr, "displayName") {
					t.Errorf("stderr = %q, %v", stderr, err)
				}

				return
			}

			clitest.WantCLIError(t, err, clierrors.ExitAuth, "acts as the agent Baldur, not as the agent Balto")
		})
	}
}

// TestAnAgentStartsWithItsSpecSent follows one over three starts.
func TestAnAgentStartsWithItsSpecSent(t *testing.T) {
	for name, signIn := range map[string]func(*testing.T, *authtest.AgentPlatform){
		"signed in": func(t *testing.T, fake *authtest.AgentPlatform) { t.Helper(); fake.SignIn(t) },
		"with a key": func(t *testing.T, _ *authtest.AgentPlatform) {
			t.Helper()
			t.Setenv("MUSHER_API_KEY", "mush_the-agents-own")
		},
	} {
		t.Run(name, func(t *testing.T) {
			fake := newStartPlatform(t, keepsWhatItGot)
			signIn(t, fake)
			office := takesSpecs(fake)

			text, err := os.ReadFile(".musher/agent.yaml")
			if err != nil {
				t.Fatal(err)
			}

			for _, start := range []struct {
				text       string
				told, sent int
				lines      int
			}{{string(text), 1, 1, 3}, {string(text), 0, 0, 1}, {string(text) + "# more\n", 0, 2, 2}} {
				rewriteSpec(t, start.text)

				stderr, err := begin(t, nil)
				if err != nil {
					t.Fatal(err)
				}

				wantConnected(t, stderr, connected)

				told, sent := strings.Index(stderr, sentTo), strings.Index(stderr, "Sent the spec, revision ")
				if (told >= 0) != (start.told > 0) || (sent >= 0) != (start.sent > 0) || told > sent || strings.Count(stderr, "\n") != start.lines {
					t.Errorf("it said %q", stderr)
				}

				if start.sent > 0 && (len(office.kept) != start.sent || office.kept[start.sent-1] != start.text) {
					t.Errorf("Musher keeps %q", office.kept)
				}
			}
		})
	}
}

// TestNoAnswerAboutTheSpecKeepsAnAgent from starting, or for longer than it waits for
// Musher anyway.
func TestNoAnswerAboutTheSpecKeepsAnAgent(t *testing.T) {
	fake := newStartPlatform(t, keepsWhatItGot)
	takesSpecs(fake)
	slowly(t, fake, func(r *http.Request) {
		if r.URL.Path == specPath {
			// A server sees that the caller has gone once it has read the body.
			_, _ = io.Copy(io.Discard, r.Body)

			<-r.Context().Done()
		}
	})

	began := time.Now()

	stderr, err := begin(t, func(starter *starter) { starter.patience = 2 * time.Second })
	if err != nil {
		t.Fatal(err)
	}

	if took := time.Since(began); took > checkPatience/2 {
		t.Errorf("it took %v", took)
	}

	wantConnected(t, stderr, connected)
	wantFile(t, "briefing", "Balto never deploys.")
	clitest.WantAll(t, stderr, "Musher did not answer about the spec in time. The next start sends it")
}

// TestWhoeverLeavesMusherOutSendsNoSpec is about the flags that say so.
func TestWhoeverLeavesMusherOutSendsNoSpec(t *testing.T) {
	fake := newStartPlatform(t, keepsWhatItGot)
	fake.SignIn(t)
	takesSpecs(fake)

	for _, args := range [][]string{{"run", "--no-connect"}, {"run", "--dry-run"}, {"link", "--dry-run"}} {
		if _, stderr, err := run(t, fake, append([]string{"agent"}, args...)...); err != nil || strings.Contains(stderr, "Sent the spec") {
			t.Errorf("%v: stderr = %q, %v", args, stderr, err)
		}
	}

	if fake.Calls() != "" {
		t.Errorf("the API was asked: %s", fake.Calls())
	}
}
