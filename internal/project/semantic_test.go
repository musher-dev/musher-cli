package project_test

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/musher-dev/musher-cli/internal/document"
	"github.com/musher-dev/musher-cli/internal/project"
)

// webComponent and appBlueprint are valid, and each case changes them.
const (
	webComponent = `specVersion: v2
kind: COMPONENT
metadata: {revision: 1, description: Serves the app.}
spec:
  type: SERVICE
  workload:
    source: {image: "ghcr.io/acme/web:v1"}
    endpoints: {http: {protocol: HTTP, targetPort: 8080}}
    health: {readiness: {http: {endpoint: http, path: /healthz}}}
  contract:
    inputs:
      token: {description: The token., schema: {type: string, minLength: 8}, sensitive: true, target: {envVar: TOKEN}}
      count: {description: How many., schema: {type: integer}, default: 1, target: {envVar: COUNT}}
    outputs:
      url: {description: The address., schema: {type: string}, from: {endpoint: http, property: publicURL}}
`
	appBlueprint = `specVersion: v2
kind: BLUEPRINT
metadata: {slug: app, revision: 1, description: An app.}
spec:
  parameters: {token: {generator: {}}}
  nodes:
    web:
      componentRef: ./web.yaml
      compute: {profile: general.standard.small}
      exposure: {http: PUBLIC}
      bindings: {token: {parameter: token}}
`
)

// semanticCase is a change to one of the two documents, and what it breaks.
type semanticCase struct {
	// component says that the component document is changed and checked.
	component bool
	from, to  string
	want      []broken
}

type broken struct {
	rule    project.Rule
	code    document.Code
	pointer string
}

// semanticCases are conditions that no case of the corpora has.
var semanticCases = map[string]semanticCase{
	"the blueprint as it is": {},
	"the component as it is": {component: true},
	"an endpoint nobody declares": {
		from: "http: PUBLIC", to: "http: PUBLIC, admin: PRIVATE",
		want: []broken{{project.RuleExposure, "ERR_UNKNOWN_ENDPOINT", "/spec/nodes/web/exposure/admin"}},
	},
	"a connection of no node": {
		from: "token: {parameter: token}", to: "token: {parameter: token}, count: {node: db, connection: main}",
		want: []broken{
			{project.RuleConnectionBinding, "ERR_INVALID_CONNECTION_BINDING", "/spec/nodes/web/bindings/count"},
			{project.RuleProvidedBinding, "ERR_UNKNOWN_NODE", "/spec/nodes/web/bindings/count/node"},
		},
	},
	"a generated text for a number": {
		from: "token: {parameter: token}", to: "token: {parameter: token}, count: {parameter: other}",
		want: []broken{{project.RuleGeneratedType, "ERR_VALUE_CONSTRAINT", "/spec/parameters/other/generator"}},
	},
	"an API key in a blueprint whose component is in a catalog": {
		from: "./web.yaml", to: "018f6b3a-4c21-7b8e-9d5f-2a1c6e0b4d73\n      revision: 3",
	},
	"an endpoint that an output reads": {
		component: true, from: "endpoint: http, property", to: "endpoint: admin, property",
		want: []broken{{project.RuleEndpointExists, "ERR_UNKNOWN_ENDPOINT", "/spec/contract/outputs/url/from"}},
	},
	"an input of another type": {
		component: true, from: "from: {endpoint: http, property: publicURL}", to: "from: {input: count}",
		want: []broken{{project.RuleForwardedInput, "ERR_VALUE_CONSTRAINT", "/spec/contract/outputs/url/from/input"}},
	},
	"a required property that is not declared": {
		component: true, from: "{type: integer}, default: 1",
		to:   "{type: object, properties: {}, required: [a], additionalProperties: false}, default: {}",
		want: []broken{{project.RuleValueSchema, "ERR_INVALID_VALUE_SCHEMA", "/spec/contract/inputs/count/schema"}},
	},
	"a member that does not fit a list": {
		component: true, from: "{type: integer}, default: 1", to: "{type: array, items: {type: string, enum: [a]}}, default: [a, b]",
		want: []broken{{project.RuleArrayValue, "ERR_VALUE_CONSTRAINT", "/spec/contract/inputs/count/default"}},
	},
}

func runSemanticCases(t *testing.T, seen *reported) {
	t.Helper()

	for name, tc := range semanticCases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			files := map[string]string{"blueprint.yaml": appBlueprint, "web.yaml": webComponent}

			checked := "blueprint.yaml"
			if tc.component {
				checked = "web.yaml"
			}

			files[checked] = strings.Replace(files[checked], tc.from, tc.to, 1)
			if strings.Contains(tc.to, "parameter: other") {
				files[checked] = strings.Replace(files[checked], "token: {generator: {}}", "token: {generator: {}}, other: {generator: {}}", 1)
			}

			if strings.Contains(tc.to, "revision: 3") {
				delete(files, "web.yaml")

				files[checked] = strings.Replace(files[checked], "http: PUBLIC", "http: {visibility: PUBLIC, access: RESTRICTED, apiKey: {parameter: token}}", 1)
				files[checked] = strings.Replace(files[checked], "{token: {parameter: token}}", "{size: {value: 1}}", 1)
			}

			got := checkOne(t, files, checked)
			seen.add(got)

			if found := brokenIn(got); !slices.Equal(found, tc.want) {
				t.Errorf("found %+v, want %+v in:\n%s", found, tc.want, render(t, got))
			}
		})
	}

	t.Run("a generated value that its input can refuse is a warning", func(t *testing.T) {
		t.Parallel()

		short := strings.Replace(webComponent, "minLength: 8", "maxLength: 8", 1)
		got := checkOne(t, map[string]string{"blueprint.yaml": appBlueprint, "web.yaml": short}, "blueprint.yaml")
		seen.add(got)

		want := []broken{{project.RuleGeneratorFits, "WARN_GENERATOR_OUTSIDE_SCHEMA", "/spec/parameters/token/generator"}}
		if found := brokenIn(got); !slices.Equal(found, want) || got.Status != project.StatusValid {
			t.Errorf("found %+v and %s, want %+v and VALID", found, got.Status, want)
		}
	})
}

// checkOne writes an item named app and checks one of its files.
func checkOne(t *testing.T, files map[string]string, checked string) *project.Result {
	t.Helper()

	root := filepath.Join(t.TempDir(), "app")
	for name, content := range files {
		write(t, filepath.Join(root, name), content)
	}

	return validateOne(t, filepath.Join(root, checked))
}

func brokenIn(result *project.Result) []broken {
	var found []broken

	for i := range result.Diagnostics {
		diagnostic := &result.Diagnostics[i]
		found = append(found, broken{project.RuleOf(diagnostic), diagnostic.Code, diagnostic.Pointer})
	}

	return found
}

// TestAReadinessProbeIsAsked is the rule people meet most often, in the words
// they read.
func TestAReadinessProbeIsAsked(t *testing.T) {
	t.Parallel()

	probe := "    health: {readiness: {http: {endpoint: http, path: /healthz}}}\n"

	for _, protocol := range []string{"HTTP", "HTTPS", "WS", "GRPC", "TCP"} {
		component := strings.NewReplacer(probe, "", "protocol: HTTP,", "protocol: "+protocol+",",
			"property: publicURL", "property: privateAddress").Replace(webComponent)
		got := checkOne(t, map[string]string{"blueprint.yaml": appBlueprint, "web.yaml": component}, "blueprint.yaml")

		var want []broken
		if protocol != "TCP" {
			want = []broken{{project.RuleReadiness, "ERR_READINESS_REQUIRED", "/spec/nodes/web/exposure/http"}}
		}

		if found := brokenIn(got); !slices.Equal(found, want) {
			t.Fatalf("%s: found %+v, want %+v", protocol, found, want)
		}

		if want == nil {
			continue
		}

		reported := got.Diagnostics[0]
		if reported.Line != 10 || !strings.Contains(reported.Message, "add health.readiness to the component") ||
			!slices.Equal(reported.Related, []project.Location{{Artifact: "./web.yaml", Pointer: "/spec/workload"}}) {
			t.Errorf("%s: reported %+v", protocol, reported)
		}
	}
}

// TestADependencyIsAskedToBeFinished tells a component that is wrong from one
// that lacks what the platform asks before it publishes it.
func TestADependencyIsAskedToBeFinished(t *testing.T) {
	t.Parallel()

	for name, tt := range map[string]struct {
		from, to string
		want     []project.Location
	}{
		"no description of an input": {
			"count: {description: How many., ", "count: {",
			[]project.Location{{Artifact: "./web.yaml", Pointer: "/spec/contract/inputs/count"}},
		},
		"its own description": {", description: Serves the app.", "", nil},
		"wrong itself":        {"endpoint: http, path", "endpoint: admin, path", []project.Location{{Artifact: "./web.yaml"}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			component := strings.Replace(webComponent, tt.from, tt.to, 1)
			got := checkOne(t, map[string]string{"blueprint.yaml": appBlueprint, "web.yaml": component}, "blueprint.yaml")

			if tt.want == nil {
				if len(got.Diagnostics) != 0 {
					t.Errorf("reported %+v", got.Diagnostics)
				}

				return
			}

			if len(got.Diagnostics) != 1 || got.Diagnostics[0].Code != "ERR_INVALID_DEPENDENCY" ||
				!slices.Equal(got.Diagnostics[0].Related, tt.want) || got.Diagnostics[0].Repeats() != (name == "wrong itself") {
				t.Errorf("reported %+v", got.Diagnostics)
			}
		})
	}
}

func TestMarkdownOutsideTheProfile(t *testing.T) {
	t.Parallel()

	for source, want := range map[string][3]bool{
		"<b>bold</b>":                    {true, false, false},
		"<div>\nblock\n</div>":           {true, false, false},
		"<!-- a comment -->":             {true, false, false},
		"`<b>` and\n\n```\n<b>\n```":     {},
		"[a](HTTPS://acme.dev)":          {},
		"[a](#there) [b](mailto:a@b.co)": {},
		"[a](&#104;ttps://acme.dev)":     {},
		"<https://acme.dev> <a@b.co>":    {},
		"<ftp://acme.dev>":               {false, true, false},
		"[a](javascript:alert)":          {false, true, false},
		"[a](/docs)":                     {false, true, false},
		"[a][b]\n\n[b]: file:///etc":     {false, true, false},
		"![a](media/a.png)":              {},
		"![a](https://acme.dev/a.png)":   {false, false, true},
		"![a](media/../a.png)":           {false, false, true},
	} {
		html, link, image := project.NotAllowedIn(source)
		if got := [3]bool{html, link, image}; got != want {
			t.Errorf("%q: HTML, link and image are %v, want %v", source, got, want)
		}
	}
}

// TestSchedulePeriod works out the shortest time between two runs.
func TestSchedulePeriod(t *testing.T) {
	t.Parallel()

	const day = 24 * time.Hour

	for cron, want := range map[string]time.Duration{
		"* * * * *":                      time.Minute,
		"*/7 * * * *":                    4 * time.Minute, // 56 to 00
		"0 9 * * *":                      day,
		"0 9,17 * * *":                   8 * time.Hour,
		"50 23,0 * * *":                  50*time.Minute + 10*time.Minute, // 23:50 to 00:50
		"0 0 * * 1-5":                    day,
		"0 0 * * 1":                      7 * day,
		"0 0 1 * *":                      28 * day,
		"0 0 1 1 *":                      365 * day,
		"0 0 29 2 *":                     4*365*day + day,
		"0 0 31 2 *":                     0,
		"0 0 1 * 1":                      day, // a day that is either is due
		"5/20 * * * *":                   20 * time.Minute,
		"0 0 1,15\t* *":                  14 * day,
		"0 0 1 1/99999999999999999999 *": 365 * day,
	} {
		if got, valid := project.PeriodOf(cron); !valid || got != want {
			t.Errorf("%q: %v and %v, want %v", cron, got, valid, want)
		}
	}

	for _, cron := range []string{
		"60 * * * *", "* 24 * * *", "* * 0 * *", "* * * 13 *", "* * * * 7", "*/0 * * * *", "5-1 * * * *", "MON * * * *", "1, * * * *", "* * * *",
	} {
		if _, valid := project.PeriodOf(cron); valid {
			t.Errorf("%q was accepted", cron)
		}
	}
}
