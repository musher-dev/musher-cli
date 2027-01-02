package desksetup

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/cli/clitest"
	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

const (
	me  = "01a29b93-0000-7000-8000-000000000001"
	ada = "01a29b93-0000-7000-8000-000000000002"
)

var run = clitest.Against(func(service clitest.Service) []*cobra.Command {
	return Commands(kit.Factory{Service: service})
})

// fakeDesks is an organization with the desk support, which somebody has set up in part.
type fakeDesks struct {
	clitest.Acme
	clitest.Recorder

	notAMember bool
}

func (f *fakeDesks) ListOrganizations(context.Context) ([]client.Organization, error) {
	acme := client.Organization{ID: "org-1", Handle: "acme", Name: "Acme", Membership: &client.Membership{UserID: me}}
	if f.notAMember {
		acme.Membership = nil
	}

	return []client.Organization{acme}, nil
}

func (*fakeDesks) ListMembers(_ context.Context, _ string, _ int, cursor string) (*client.Page[client.Member], error) {
	if cursor == "" {
		return &client.Page[client.Member]{
			Data: []client.Member{{UserID: me, Email: "me@acme.com"}}, Meta: client.PageMeta{HasMore: true, NextCursor: "2"},
		}, nil
	}

	return &client.Page[client.Member]{Data: []client.Member{{UserID: ada, Email: "ada@acme.com"}}}, nil
}

func (*fakeDesks) ListDesks(context.Context, string, int, string) (*client.Page[client.DeskSummary], error) {
	return &client.Page[client.DeskSummary]{Data: []client.DeskSummary{{ID: "desk-1", Handle: "support", Name: "Support"}}}, nil
}

func (*fakeDesks) GetDesk(context.Context, string, string) (*client.Desk, error) {
	return &client.Desk{
		ID: "desk-1", Handle: "support", Name: "Support", Purpose: "Answer", SponsorID: me, ReportsTo: "Head of R&D", Revision: 7,
		ConsoleURL: "https://console.example/desks/support",
		Charter:    client.DeskCharter{SuccessCriteria: []string{"Quick"}, Owns: "The inbox", Never: "Promise a date"},
	}, nil
}

func (f *fakeDesks) changed(what string, sent any) (*client.Desk, error) {
	text, err := json.Marshal(sent)
	if err != nil {
		return nil, fmt.Errorf("encode: %w", err)
	}

	f.Record("%s %s", what, text)

	if f.Refuse != nil {
		return nil, f.Refuse
	}

	desk, err := f.GetDesk(context.Background(), "", "")
	desk.Readiness.Missing = []string{"MISSION", "ACCESS_REQUIREMENTS"}

	return desk, err
}

func (f *fakeDesks) OpenDesk(_ context.Context, _ string, input *client.OpenDeskInput) (*client.Desk, error) {
	return f.changed("open", input)
}

func (f *fakeDesks) ChangeDeskDetails(_ context.Context, _, _ string, revision int, details *client.DeskDetails) (*client.Desk, error) {
	return f.changed("details", []any{revision, details})
}

func (f *fakeDesks) ChangeDeskCharter(_ context.Context, _, _ string, revision int, charter *client.DeskCharter) (*client.Desk, error) {
	return f.changed("charter", []any{revision, charter})
}

func (f *fakeDesks) ChangeDeskChannels(_ context.Context, _, _ string, revision int, channels []client.DeskChannel) (*client.Desk, error) {
	return f.changed("channels", []any{revision, channels})
}

func some() *fakeDesks { return &fakeDesks{} }

func TestChanges(t *testing.T) {
	clitest.WantChanges(t, run, some, map[string]string{
		"create support --name Support --purpose Answer":                                          `open {"handle":"support","name":"Support","purpose":"Answer","sponsorId":"` + me + `","reportsTo":""}`,
		"create support --name Support --purpose Answer --sponsor ADA@acme.com --reports-to Head": `open {"handle":"support","name":"Support","purpose":"Answer","sponsorId":"` + ada + `","reportsTo":"Head"}`,

		// What is not named is sent as it was read.
		"update support --name Help":                          `details [7,{"name":"Help","purpose":"Answer","sponsorId":"` + me + `","reportsTo":"Head of R\u0026D"}]`,
		"update Support --reports-to=":                        `details [7,{"name":"Support","purpose":"Answer","sponsorId":"` + me + `","reportsTo":""}]`,
		"update support --sponsor " + ada:                     `details [7,{"name":"Support","purpose":"Answer","sponsorId":"` + ada + `","reportsTo":"Head of R\u0026D"}]`,
		"update support --sponsor=ada@acme.com --purpose=Ask": `details [7,{"name":"Support","purpose":"Ask","sponsorId":"` + ada + `","reportsTo":"Head of R\u0026D"}]`,
	})
}

func TestRefusals(t *testing.T) {
	clitest.WantRefusals(t, run, some, map[string]int{
		"create support --name Support":                                 clierrors.ExitUsage,
		"create support --purpose Answer":                               clierrors.ExitUsage,
		"create support --name S --purpose A --sponsor nobody@acme.com": clierrors.ExitNotFound,
		"update support": clierrors.ExitUsage,
		"update support --name Help --charter-file x.yaml":            clierrors.ExitUsage,
		"update support --channels-file x.yaml --charter-file x.yaml": clierrors.ExitUsage,
		"update support --charter-file is-not-there.yaml":             clierrors.ExitUsage,
		"update support --sponsor=":                                   clierrors.ExitNotFound,
		"update nothing --name Help":                                  clierrors.ExitNotFound,
	})

	_, _, err := run(t, &fakeDesks{notAMember: true}, "create", "support", "--name", "S", "--purpose", "A")
	clitest.WantExit(t, err, clierrors.ExitUsage, "A member of Acme has to create the desk")
}

// TestAnAPIKeyNamesTheSponsor: a key is no member, and Musher lets it create a desk.
func TestAnAPIKeyNamesTheSponsor(t *testing.T) {
	api := &fakeDesks{notAMember: true}

	_, _, err := run(t, api, "create", "support", "--name", "S", "--purpose", "A", "--sponsor", "ada@acme.com")
	if err != nil || !strings.Contains(strings.Join(api.Recorded(), "; "), `"sponsorId":"`+ada+`"`) {
		t.Fatalf("sent %q, %v", api.Recorded(), err)
	}
}

func written(t *testing.T, text string) string {
	t.Helper()

	file := filepath.Join(t.TempDir(), "file.yaml")
	if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}

	return file
}

func TestFiles(t *testing.T) {
	const kept = `"doesNotOwn":"","priorities":"","never":"Promise a date","stopsAndAsks":""}]`

	for name, test := range map[string]struct{ flag, text, sent string }{
		"a part":      {"--charter-file", "mission: Be quick", `charter [7,{"mission":"Be quick","successCriteria":["Quick"],"owns":"The inbox",` + kept},
		"cleared":     {"--charter-file", "{\"successCriteria\": [], \"owns\": \"\"}", `charter [7,{"mission":"","successCriteria":[],"owns":"",` + kept},
		"channels":    {"--channels-file", "- {system: Slack, name: '#help', link: 'https://x.example', usedFor: Questions}", `channels [7,[{"system":"Slack","name":"#help","link":"https://x.example","usedFor":"Questions"}]]`},
		"no channels": {"--channels-file", "[]", `channels [7,[]]`},
	} {
		t.Run(name, func(t *testing.T) {
			api := some()

			_, stderr, err := run(t, api, "update", "support", test.flag, written(t, test.text))
			if err != nil || strings.Join(api.Recorded(), "; ") != test.sent {
				t.Fatalf("sent %q, want %q, %v", api.Recorded(), test.sent, err)
			}

			clitest.WantAll(t, stderr, "Updated the desk support", "it does not say why the work matters. Give it a mission with 'musher desk update support --charter-file <file>'",
				"a person has yet to confirm what its staff must be able to reach. Do that at https://console.example/desks/support")
		})
	}
}

func TestWrongFiles(t *testing.T) {
	for name, test := range map[string]struct{ flag, text, says string }{
		"an unknown part":    {"--charter-file", "mission: A\nmision: B", "file.yaml:2 /mision: a charter has no such part"},
		"a part, no text":    {"--charter-file", "owns: [a]", "/owns: it has to be text"},
		"criteria, no list":  {"--charter-file", "successCriteria: Quick", "/successCriteria: it has to be a list"},
		"criteria, no lines": {"--charter-file", "successCriteria: [1]", "/successCriteria: it has to be a list"},
		"no charter":         {"--charter-file", "Just words", "it has no parts of a charter"},
		"empty":              {"--charter-file", "{}", "it has no parts of a charter"},
		"no YAML":            {"--charter-file", "a: [", "as YAML or JSON, so nothing was changed"},
		"channels, no list":  {"--channels-file", "channels: []", "it has to be a list of channels"},
		"a channel, no name": {"--channels-file", "- {system: Slack, link: 'https://x.example', usedFor: A}", "/0: a channel needs all of"},
		"a channel, more":    {"--channels-file", "- {system: Slack, room: A}", "/0/room: a channel has system"},
		"a channel, text":    {"--channels-file", "- Slack", "/0: a channel has system"},
	} {
		t.Run(name, func(t *testing.T) {
			api := some()

			_, _, err := run(t, api, "update", "support", test.flag, written(t, test.text))
			clitest.WantExit(t, err, clierrors.ExitInvalidSpec, test.says)

			if len(api.Recorded()) != 0 {
				t.Errorf("sent %q", api.Recorded())
			}
		})
	}
}

// TestRefusedByMusher says what a person can do about it.
func TestRefusedByMusher(t *testing.T) {
	details := map[string]string{"validation-error": "sponsorId must be a member of the organization: " + ada + " is not one."}
	create := []string{"create", "support", "--name", "S", "--purpose", "A"}
	update := []string{"update", "support", "--name", "S"}

	for name, test := range map[string]struct {
		args   []string
		status int
		slug   string
		code   int
		says   string
	}{
		"the handle is taken": {create, 409, "resource-conflict", clierrors.ExitConflict, "Another desk has the handle support already"},
		"desks are off":       {create, 404, "not-found", clierrors.ExitNotFound, "This organization has no desks to show"},
		"no permission":       {create, 403, "forbidden", clierrors.ExitPermission, "Could not create the desk"},
		"no member":           {create, 422, "validation-error", clierrors.ExitInvalidSpec, "Could not create the desk"},
		"may not change it":   {update, 403, "forbidden", clierrors.ExitPermission, "Could not change the desk"},
		"changed meanwhile":   {update, 409, "revision-conflict", clierrors.ExitConflict, "Somebody else changed the desk support just now, so nothing was changed"},
		"closed":              {update, 409, "immutable-state", clierrors.ExitConflict, "The desk support is closed"},
		"gone":                {update, 404, "not-found", clierrors.ExitNotFound, "No desk with the handle, name or id support"},
	} {
		t.Run(name, func(t *testing.T) {
			api := some()
			api.Refuse = &client.HTTPStatusError{
				Status: test.status, RequestID: "req-1", Detail: details[test.slug],
				Problem: &client.Problem{Type: "https://api.musher.dev/errors/" + test.slug, Status: test.status},
			}

			_, _, err := run(t, api, test.args...)
			clitest.WantExit(t, err, test.code, test.says)

			if !strings.Contains(err.Error(), details[test.slug]) {
				t.Errorf("error = %q, want the reason that Musher gives", err)
			}

			// A desk that is gone is the one refusal that is told as if Musher had not been asked.
			var failure *clierrors.CLIError
			if name != "gone" && (!clierrors.As(err, &failure) || failure.RequestID != "req-1") {
				t.Errorf("error = %#v, want the id of the request", err)
			}
		})
	}
}
