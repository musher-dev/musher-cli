package workflow

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func parsed(t *testing.T, text string) map[string]any {
	t.Helper()

	var value map[string]any
	if err := json.Unmarshal([]byte(text), &value); err != nil {
		t.Fatal(err)
	}

	return value
}

func TestDropBuildKeepsWhatSomethingElseReads(t *testing.T) {
	t.Parallel()

	component := parsed(t, `{"spec": {
		"workload": {
			"build": {"dockerfile": "Dockerfile", "secrets": {
				"ONLY": {"input": "onlyBuild"}, "TARGET": {"input": "alsoEnv"},
				"PROBE": {"input": "alsoProbe"}, "OUTPUT": {"input": "alsoOutput"}
			}},
			"health": {"readiness": {"http": {"auth": {"bearer": {"input": "alsoProbe"}}}}}
		},
		"contract": {
			"inputs": {
				"onlyBuild": {"sensitive": true}, "alsoEnv": {"target": {"envVar": "TOKEN"}},
				"alsoProbe": {"sensitive": true}, "alsoOutput": {"sensitive": true}
			},
			"outputs": {"token": {"from": {"input": "alsoOutput"}}}
		}
	}}`)

	if dropped := dropBuild(component); !reflect.DeepEqual(dropped, []string{"onlyBuild"}) {
		t.Fatalf("dropped = %v, want only the input nothing else reads", dropped)
	}

	inputs := object(component, "spec", "contract", "inputs")
	if len(inputs) != 3 || inputs["onlyBuild"] != nil || object(component, "spec", "workload")["build"] != nil {
		t.Errorf("component = %v", component)
	}
}

func TestDropBindingsDropsParametersNothingReads(t *testing.T) {
	t.Parallel()

	blueprint := parsed(t, `{"spec": {
		"nodes": {
			"web": {"bindings": {
				"onlyBuild": {"parameter": "buildToken"}, "shared": {"parameter": "sharedToken"},
				"hashed": {"parameter": "digest"}, "templated": {"template": "x${{ parameters.fragment }}", "format": "TEXT"}
			}},
			"other": {"bindings": {"url": {"template": "redis://:${{parameters.sharedToken}}@h", "format": "URL"}}}
		},
		"parameters": {
			"buildToken": {}, "sharedToken": {}, "fragment": {}, "untouched": {},
			"digest": {"hash": {"parameter": "source"}}, "source": {"generator": {}}
		}
	}}`)

	dropBindings(blueprint, "web", []string{"onlyBuild", "shared", "hashed", "templated"})

	if got := sortedKeys(object(blueprint, "spec", "parameters")); !reflect.DeepEqual(got, []string{"sharedToken", "untouched"}) {
		t.Errorf("parameters = %v", got)
	}

	if object(blueprint, "spec", "nodes", "web")["bindings"] != nil {
		t.Error("the node keeps an empty bindings")
	}
}

func TestRequiredParameters(t *testing.T) {
	t.Parallel()

	blueprint := parsed(t, `{"spec": {
		"nodes": {"web": {"bindings": {
			"a": {"parameter": "needed"}, "b": {"parameter": "optional"}, "c": {"parameter": "defaulted"},
			"d": {"parameter": "generated"}, "e": {"parameter": "variable"}, "f": {"parameter": "nullDefault"},
			"g": {"template": "p-${{ parameters.inTemplate }}", "format": "TEXT"}, "h": {"parameter": "unknown"}
		}}},
		"parameters": {
			"needed": {}, "optional": {}, "defaulted": {"default": ""}, "generated": {"generator": {}},
			"variable": {"from": "${{ variables.x }}"}, "nullDefault": {"default": null}, "inTemplate": {}, "unknown": {}
		}
	}}`)
	component := parsed(t, `{"spec": {"contract": {"inputs": {
		"a": {}, "b": {"required": false}, "c": {}, "d": {}, "e": {}, "f": {}, "g": {"required": true}
	}}}}`)

	got := requiredParameters(blueprint, func(map[string]any) map[string]any { return component })
	if !reflect.DeepEqual(got, []string{"inTemplate", "needed"}) {
		t.Errorf("required = %v", got)
	}

	if got := requiredParameters(blueprint, func(map[string]any) map[string]any { return nil }); len(got) != 0 {
		t.Errorf("required = %v for a component that cannot be read, want none", got)
	}
}

func TestSetEnv(t *testing.T) {
	t.Parallel()

	const secret = "s3cr3t-value"

	component := `{"spec": {"contract": {"inputs": {
		"level": {"schema": {"type": "string"}, "target": {"envVar": "LEVEL"}},
		"count": {"schema": {"type": "integer"}, "target": {"envVar": "COUNT"}},
		"token": {"schema": {"type": "string"}, "sensitive": true, "target": {"envVar": "TOKEN"}},
		"loose": {"schema": {"type": "string"}, "sensitive": true, "target": {"envVar": "LOOSE"}},
		"made": {"schema": {"type": "string"}, "sensitive": true, "target": {"envVar": "MADE"}},
		"peer": {"schema": {"type": "string"}, "target": {"envVar": "PEER"}}
	}}}}`
	blueprint := `{"spec": {
		"nodes": {"web": {"bindings": {
			"level": {"value": "info"}, "token": {"parameter": "token"}, "made": {"parameter": "made"},
			"peer": {"node": "db", "output": "address"}
		}}},
		"parameters": {"token": {}, "made": {"generator": {}}}
	}}`

	tests := []struct {
		key, value string
		parameter  string
		binding    any
		wantErr    string
	}{
		{key: "LEVEL", value: "debug", binding: map[string]any{"value": "debug"}},
		{key: "COUNT", value: "3", binding: map[string]any{"value": json.Number("3")}},
		{key: "COUNT", value: secret, wantErr: "an integer"},
		{key: "TOKEN", value: secret, parameter: "token"},
		{key: "LOOSE", value: secret, wantErr: "sensitive"},
		{key: "MADE", value: secret, wantErr: "platform supplies"},
		{key: "PEER", value: secret, wantErr: "another node"},
		{key: "NEW_ONE", value: "x", binding: map[string]any{"value": "x"}},
	}

	names := map[string]string{"LEVEL": "level", "COUNT": "count", "NEW_ONE": "envNewOne"}

	for _, tt := range tests {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			t.Parallel()

			component, blueprint := parsed(t, component), parsed(t, blueprint)

			parameter, submitted, err := setEnv(component, blueprint, "web", tt.key, tt.value)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || !strings.Contains(err.Error(), tt.key) {
					t.Errorf("error = %v, want %q and the name", err, tt.wantErr)
				}

				if err != nil && strings.Contains(err.Error(), secret) {
					t.Errorf("error = %v, which repeats the value", err)
				}

				return
			}

			if err != nil || parameter != tt.parameter {
				t.Fatalf("parameter = %q, error = %v", parameter, err)
			}

			if tt.parameter != "" && submitted != tt.value {
				t.Errorf("submitted = %v", submitted)
			}

			if name := names[tt.key]; name != "" {
				if got := object(blueprint, "spec", "nodes", "web", "bindings")[name]; !reflect.DeepEqual(got, tt.binding) {
					t.Errorf("binding = %v, want %v", got, tt.binding)
				}
			}

			raw, err := json.Marshal([]any{component, blueprint})
			if err != nil || strings.Contains(string(raw), secret) {
				t.Errorf("the documents hold the secret (%v)", err)
			}
		})
	}
}

func TestWithoutTag(t *testing.T) {
	t.Parallel()

	for image, want := range map[string]string{
		"ghcr.io/acme/web:v1@sha256:ab":   "ghcr.io/acme/web@sha256:ab",
		"localhost:5000/web@sha256:ab":    "localhost:5000/web@sha256:ab",
		"localhost:5000/web:v2@sha256:ab": "localhost:5000/web@sha256:ab",
		"ghcr.io/acme/web:v1":             "ghcr.io/acme/web:v1",
	} {
		if got := withoutTag(image); got != want {
			t.Errorf("withoutTag(%q) = %q, want %q", image, got, want)
		}
	}
}
