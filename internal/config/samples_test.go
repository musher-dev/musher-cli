package config

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
)

// samplesFile has what each sample is read as. viper 1.21 gave the answers,
// before our own reader replaced it: a config file that somebody has must be read the same after
// any change here. So nothing writes this file, and an answer in it changes only
// together with a breaking change that customers are told about. For a new sample,
// test/viper has viper print the answer to add.
const samplesFile = "testdata/samples.json"

// sample is a config root, with what is given beside it.
type sample struct {
	name string
	// files are by their path below the config root.
	files map[string]string
	env   map[string]string
	flags Overrides
	// set is the key that is set at the end. Without one it is deploy.size.
	set   string
	value any
}

// reading is what a sample comes to. It leaves out all that is as the defaults say.
type reading struct {
	// Logs are the levels at which a problem with a file was logged.
	Logs []string `json:"logs,omitempty"`
	// Get is each setting as 'config get' has it, with its type.
	Get map[string]string `json:"get,omitempty"`
	// Text is each setting as text, where that is not simply the value.
	Text map[string]string `json:"text,omitempty"`
	// List is what 'config list' has. A default that it lacks is "(none)".
	List map[string]string `json:"list,omitempty"`
	// Used is what the commands work with.
	Used map[string]string `json:"used,omitempty"`
	// Retired are the keys that doctor names.
	Retired []string `json:"retired,omitempty"`
	// SetFails says that 'config set' refuses, and then the file must be as it was.
	SetFails bool `json:"setFails,omitempty"`
	// Written is the whole file after 'config set'.
	Written string `json:"written,omitempty"`
	// ReadBack is the key that was set, when it is then read as something else.
	ReadBack string `json:"readBack,omitempty"`
}

// yamlFiles are config.yaml files. Each is read alone, and under two sets of variables.
//
// One kind is missing, because viper did not read it the same way each time: a dotted key
// inside a group that is also a setting of its own, such as organization.name below context.
// Another: infinite retries, which as a whole number differ between kinds of processors.
var yamlFiles = map[string]string{
	"nested":                     "api:\n  url: https://x\n  retries: 2\n",
	"every setting":              "api: {url: https://x, retries: 2}\nnetwork: {ca_cert_file: /ca.pem}\nupdate: {auto_apply: false, check_interval: 1h}\nexperimental: true\ncontext: {organization: acme, environment: prod}\ndeploy: {wait: false, timeout: 1h30m, size: large}\nbuild: {repository: ghcr.io/acme/x, platform: linux/arm64, buildkit_host: 'tcp://b:1'}\n",
	"comments":                   "# mine\napi: # the address\n  url: https://x # why\n",
	"dotted keys":                "api.url: https://x\ndeploy.wait: false\n",
	"dotted and nested":          "api.url: https://dotted\napi:\n  url: https://nested\n",
	"upper case":                 "API:\n  URL: https://x\nDeploy:\n  WAIT: false\n",
	"upper case, dotted":         "API.Url: https://x\n",
	"yes, no and off":            "deploy:\n  wait: no\nexperimental: yes\nupdate:\n  auto_apply: off\n",
	"y and n":                    "deploy:\n  wait: n\nexperimental: y\n",
	"capital False":              "deploy:\n  wait: False\nexperimental: TRUE\n",
	"quoted bools":               "deploy:\n  wait: \"false\"\nexperimental: \"1\"\n",
	"bools as letters":           "deploy:\n  wait: \"f\"\nexperimental: \"T\"\n",
	"bools as numbers":           "deploy:\n  wait: 0\nexperimental: 2\n",
	"bool as fraction":           "deploy:\n  wait: 0.0\nexperimental: 0.5\n",
	"bool is no bool":            "deploy:\n  wait: nope\nupdate:\n  auto_apply: \"\"\n",
	"number as text":             "context:\n  organization: 12345\n  environment: 1.50\n",
	"number with zeros":          "context:\n  organization: 0123\n  environment: 0x1F\n",
	"large number":               "context:\n  organization: 123456789012\n  environment: 1e3\n",
	"huge number":                "context:\n  organization: 18446744073709551615\n  environment: 99999999999999999999999\n",
	"bool as text":               "context:\n  organization: true\n  environment: no\n",
	"date":                       "context:\n  organization: 2026-01-02\n  environment: 2026-01-02T03:04:05Z\n",
	"tagged":                     "context:\n  organization: !!str 12\n  environment: !mine prod\n",
	"retries as text":            "api:\n  retries: \"07\"\n",
	"retries with a space":       "api:\n  retries: \" 7\"\n",
	"retries as fraction":        "api:\n  retries: 2.9\n",
	"retries as quoted fraction": "api:\n  retries: \"2.9\"\n",
	"retries below zero":         "api:\n  retries: -1\n",
	"retries as bool":            "api:\n  retries: true\n",
	"retries as word":            "api:\n  retries: many\n",
	"duration as number":         "deploy:\n  timeout: 90\n",
	"duration as clock":          "deploy:\n  timeout: 10:30\n",
	"duration with a space":      "deploy:\n  timeout: \" 10m\"\n",
	"duration too short":         "deploy:\n  timeout: 10ms\n",
	"spaces around":              "deploy:\n  size: \"  small \"\nbuild:\n  platform: \" \"\n",
	"null":                       "api:\n  url: null\ncontext:\ndeploy: ~\n",
	"empty text":                 "api:\n  url: \"\"\n",
	"empty group":                "api: {}\n",
	"empty file":                 "",
	"only comments":              "# nothing\n",
	"only null":                  "null\n",
	"broken":                     "api: [\n",
	"a tab":                      "api:\n\turl: x\n",
	"a list":                     "- a\n",
	"one word":                   "hello\n",
	"key twice":                  "api:\n  url: a\napi:\n  url: b\n",
	"two spellings":              "api:\n  url: small\n  URL: capitals\n",
	"two spellings, other order": "API:\n  retries: 5\napi:\n  url: small\n",
	"a binary value":             "context:\n  organization: !!binary aGk=\n",
	"infinite":                   "context:\n  organization: .inf\ndeploy:\n  size: .nan\n",
	"retries in other bases":     "api:\n  retries: \"0x1F\"\n",
	"retries as half a number":   "api:\n  retries: \"-.5\"\n",
	"retries as a version":       "api:\n  retries: \"1.2.3\"\n",
	"retries with a plus":        "api:\n  retries: \"+5\"\n",
	"retries too large":          "api:\n  retries: \"99999999999999999999\"\n",
	"retries in hex, cut":        "api:\n  retries: \"0x1F.5\"\n",
	"retries in groups, cut":     "api:\n  retries: \"1_000.5\"\n",
	"retries in groups":          "api:\n  retries: \"1_000\"\n",
	"retries in octal, cut":      "api:\n  retries: \"017.5\"\n",
	"merge of a list as a key":   "foo:\n  1: x\n  <<: {[a]: 1}\n",
	"a list as a key":            "foo:\n  [a]: 1\n",
	"merge sign as text":         "foo:\n  \"<<\": x\n",
	"list in a list":             "foo:\n  - Bar: 1\n    Baz: [{Qux: 2}]\n",
	"dotted key in a list":       "foo:\n  - a.b: 1\n",
	"group below a dotted key":   "deploy.size:\n  a: 1\n",
	"anchor":                     "x: &o acme\ncontext:\n  organization: *o\n",
	"merge key":                  "base: &b\n  url: https://m\napi:\n  <<: *b\n",
	"merge key, own value":       "base: &b\n  url: https://m\n  retries: 9\napi:\n  <<: *b\n  url: https://own\n",
	"text where a group is":      "api: hello\n",
	"list where a group is":      "api: [a, b]\n",
	"group where text is":        "deploy:\n  size:\n    Large: yes\n",
	"list where text is":         "deploy:\n  size: [a, b]\n",
	"list of groups":             "deploy:\n  size:\n    - Name: a\n",
	"unknown":                    "foo:\n  Bar: 1\n  baz:\n    Qux: [1, two]\n",
	"retired":                    "oci:\n  registry_url: x\nharness:\n  scrollback_lines: 5\n",
	"retired, dotted":            "oci.registry_url: x\n",
	"numbers as keys":            "1: a\ntrue: b\napi:\n  url: z\n",
	"numbers as keys below":      "foo:\n  1: a\n  b: c\n",
	"two documents":              "api:\n  url: a\n---\napi:\n  url: b\n",
	"document markers":           "---\napi:\n  url: a\n...\n",
	"byte order mark":            "\ufeffapi:\n  url: a\n",
	"Windows line ends":          "api:\r\n  url: a\r\ndeploy:\r\n  size: b\r\n",
	"no line end":                "api:\n  url: a",
	"text over lines":            "deploy:\n  size: |\n    a\n    b\nbuild:\n  repository: >-\n    a\n    b\n",
	"not ASCII":                  "context:\n  organization: Zoë & søn 🎉\n",
	"not UTF-8":                  "context:\n  organization: Zo\xeb\n",
	"a variable in a value":      "network:\n  ca_cert_file: $HOME/ca.pem\n",
	"JSON in a YAML file":        "{\"api\": {\"url\": \"https://x\"}, \"deploy\": {\"wait\": false}}\n",
	"key with a space":           "\" api\":\n  url: x\n\"deploy.size \": y\n",
}

// variables are what the YAML files are read under.
var variables = map[string]map[string]string{
	"":                     {},
	", with variables":     {"MUSHER_API_URL": "https://env", "MUSHER_API_RETRIES": " 3", "MUSHER_DEPLOY_WAIT": "0", "MUSHER_CONTEXT_ORGANIZATION": "env"},
	", with odd variables": {"MUSHER_API_URL": "", "MUSHER_API_RETRIES": "x", "MUSHER_DEPLOY_WAIT": "nope", "MUSHER_CONTEXT_ORGANIZATION": " "},
}

func samples() []sample {
	const profile = "profiles/p/config.yaml"

	inProfile := Overrides{Profile: "p"}
	base := "api:\n  url: https://base\n  retries: 2\ndeploy:\n  size: base\n"

	var all []sample

	for name, content := range yamlFiles {
		for under, env := range variables {
			all = append(all, sample{name: "file: " + name + under, files: map[string]string{"config.yaml": content}, env: env})
		}

		// The same file as a profile, over a base file.
		all = append(all, sample{
			name: "profile: " + name, files: map[string]string{"config.yaml": base, profile: content}, flags: inProfile,
		})
	}

	// Only JSON and YAML in the other files: each is read as YAML.
	for _, name := range otherNames {
		content := "api:\n  url: https://" + name + "\n"

		switch filepath.Ext(name) {
		case ".json":
			content = `{"api": {"url": "https://` + name + `"}}`
		case ".toml", ".ini":
			content = "[api]\nurl = \"https://x\"\n"
		case ".hcl", ".tfvars", ".properties", ".props", ".prop", ".env", ".dotenv":
			content = "api.url = \"https://x\"\n"
		}

		all = append(all,
			sample{name: "name: " + name + " in its own format", files: map[string]string{name: content}, set: "-"},
			sample{name: "name: " + name + " with YAML", files: map[string]string{name: "api: {url: https://yaml}\n"}, set: "-"},
			sample{name: "name: profile's " + name, files: map[string]string{"profiles/p/" + name: base}, flags: inProfile, set: "-"})
	}

	everyVariable := map[string]string{
		"MUSHER_API_URL": "https://env", "MUSHER_API_RETRIES": "9", "MUSHER_NETWORK_CA_CERT_FILE": "/env.pem",
		"MUSHER_UPDATE_AUTO_APPLY": "true", "MUSHER_UPDATE_CHECK_INTERVAL": "2h", "MUSHER_EXPERIMENTAL": "false",
		"MUSHER_CONTEXT_ORGANIZATION": "envorg", "MUSHER_CONTEXT_ENVIRONMENT": "envenv", "MUSHER_DEPLOY_WAIT": "true",
		"MUSHER_DEPLOY_TIMEOUT": "3h", "MUSHER_DEPLOY_SIZE": "envsize", "MUSHER_BUILD_REPOSITORY": "envrepo",
		"MUSHER_BUILD_PLATFORM": "envplatform", "MUSHER_BUILD_BUILDKIT_HOST": "envhost",
	}
	flags := Overrides{APIURL: "https://flag", Organization: "flagorg", Profile: "p"}
	every := yamlFiles["every setting"]

	return append(all,
		sample{name: "wins: no file"},
		sample{name: "wins: every variable, no file", env: everyVariable},
		sample{name: "wins: every variable over the file", files: map[string]string{"config.yaml": every}, env: everyVariable},
		sample{name: "wins: every variable over the profile", files: map[string]string{profile: every}, env: everyVariable, flags: inProfile},
		sample{name: "wins: flags over the file and the profile", files: map[string]string{"config.yaml": every, profile: base}, flags: flags},
		sample{name: "wins: flags over variables, files and profile", files: map[string]string{"config.yaml": every, profile: base}, env: everyVariable, flags: flags},
		sample{name: "wins: flags over a file with text where a group is", files: map[string]string{"config.yaml": "api: hello\n"}, flags: flags},
		sample{name: "wins: the profile over the file", files: map[string]string{"config.yaml": every, profile: base}, flags: inProfile},
		sample{name: "wins: a profile without a file", files: map[string]string{"config.yaml": base}, flags: inProfile},
		sample{name: "wins: a broken file below a profile", files: map[string]string{"config.yaml": "api: [", profile: base}, flags: inProfile},
		sample{name: "wins: text below a profile's group", files: map[string]string{"config.yaml": "api: hello\n", profile: base}, flags: inProfile},
		sample{name: "wins: a dotted key below a profile's group", files: map[string]string{"config.yaml": "api.url: https://dotted\n", profile: base}, flags: inProfile},
		sample{name: "wins: upper case below a profile's group", files: map[string]string{"config.yaml": "API: {URL: https://upper}\n", profile: base}, flags: inProfile},

		sample{name: "variables: words for yes", env: map[string]string{"MUSHER_EXPERIMENTAL": "TRUE", "MUSHER_DEPLOY_WAIT": "F", "MUSHER_UPDATE_AUTO_APPLY": "no"}},
		sample{name: "variables: spaces around", env: map[string]string{"MUSHER_DEPLOY_WAIT": " false ", "MUSHER_DEPLOY_TIMEOUT": " 5m", "MUSHER_DEPLOY_SIZE": " a "}},
		sample{name: "variables: numbers", env: map[string]string{"MUSHER_API_RETRIES": "2.9", "MUSHER_DEPLOY_TIMEOUT": "90", "MUSHER_CONTEXT_ORGANIZATION": "0123"}},
		sample{name: "variables: one with the name of a group", env: map[string]string{"MUSHER_API": "x"}},
		sample{name: "variables: one with the name of a group, over the file", files: map[string]string{"config.yaml": every}, env: map[string]string{"MUSHER_DEPLOY": "x"}},
		sample{name: "variables: an unknown key of the file", files: map[string]string{"config.yaml": yamlFiles["unknown"]}, env: map[string]string{"MUSHER_FOO_BAR": "env"}},

		sample{name: "set: no file yet"},
		sample{name: "set: a bool", files: map[string]string{"config.yaml": every}, set: "deploy.wait", value: true},
		sample{name: "set: a number", files: map[string]string{"config.yaml": every}, set: "api.retries", value: 7},
		sample{name: "set: text that looks like a bool", set: "context.organization", value: "true"},
		sample{name: "set: text that looks like a number", set: "context.organization", value: "0123"},
		sample{name: "set: empty text", files: map[string]string{"config.yaml": every}, set: "deploy.size", value: ""},
		sample{name: "set: a key of its own", files: map[string]string{"config.yaml": every}, set: "experimental", value: false},
		sample{name: "set: over a dotted key", files: map[string]string{"config.yaml": "deploy.size: dotted\n"}},
		sample{name: "set: over upper case", files: map[string]string{"config.yaml": "Deploy: {SIZE: upper}\n"}},
		sample{name: "set: under a variable", env: map[string]string{"MUSHER_DEPLOY_SIZE": "env"}},
		sample{name: "set: under flags", files: map[string]string{"config.yaml": base}, flags: Overrides{APIURL: "https://flag", Organization: "flagorg", APIKey: "not-a-key"}},
		sample{name: "set: first in a profile", files: map[string]string{"config.yaml": base}, flags: inProfile},
	)
}

// otherNames are the names that the base file may have beside config.yaml, the first one
// found being read. That it may is not documented, and somebody may have one.
// 'config set' with one of these is not among the samples: see musher-cli#331.
var otherNames = []string{
	"config.json", "config.toml", "config.yml", "config.properties", "config.props", "config.prop", "config.hcl",
	"config.tfvars", "config.dotenv", "config.env", "config.ini", "config", "config.txt", "Config.yaml.bak", ".config.yaml",
}

// TestSamplesAreReadAsBefore reads each sample and compares all that comes of it.
func TestSamplesAreReadAsBefore(t *testing.T) {
	raw, err := os.ReadFile(samplesFile)
	if err != nil {
		t.Fatal(err)
	}

	var saved map[string]json.RawMessage
	if err := json.Unmarshal(raw, &saved); err != nil {
		t.Fatal(err)
	}

	isolateConfig(t)

	plain := Load()

	for _, given := range samples() {
		t.Run(given.name, func(t *testing.T) {
			got := encode(t, read(t, &given, plain))

			want, ok := saved[given.name]
			if !ok {
				t.Fatalf("%s has no answer for it. Add:\n%q: %s", samplesFile, given.name, got)
			}

			var compact bytes.Buffer
			if err := json.Compact(&compact, want); err != nil {
				t.Fatal(err)
			}

			if got != compact.String() {
				t.Errorf("a config file that somebody has is read differently.\n got: %s\nwant: %s", got, compact.String())
			}
		})

		delete(saved, given.name)
	}

	for name := range saved {
		t.Errorf("%s answers for %q, which is no sample", samplesFile, name)
	}
}

// TestFirstConfigFileFoundWins has every name at once, and takes away the one that is
// read until none is left.
func TestFirstConfigFileFoundWins(t *testing.T) {
	want := []string{
		"config.json", "config.toml", "config.yaml", "config.yml", "config.properties", "config.props", "config.prop",
		"config.hcl", "config.tfvars", "config.dotenv", "config.env", "config.ini", "config", DefaultAPIURL,
	}

	dir := isolateConfig(t)
	for _, name := range want[:len(want)-1] {
		writeSample(t, dir, name, "api: {url: "+name+"}\n")
	}

	for _, name := range want {
		if got := Load().APIURL(); got != name {
			t.Fatalf("read %s, want %s", got, name)
		}

		if name != DefaultAPIURL {
			if err := os.Remove(filepath.Join(dir, name)); err != nil {
				t.Fatal(err)
			}
		}
	}
}

// TestConfigFileIsNoDirectory: a directory of that name is passed over.
func TestConfigFileIsNoDirectory(t *testing.T) {
	dir := isolateConfig(t)
	if err := os.Mkdir(filepath.Join(dir, "config.json"), 0o700); err != nil {
		t.Fatal(err)
	}

	writeConfigFile(t, dir, "api: {url: https://x}\n")

	if got := Load().APIURL(); got != "https://x" {
		t.Errorf("read %s", got)
	}
}

// TestVariableInTheConfigFolder: one in the path of the folder is filled in to read the
// base file, and one that is not set is empty. A profile's folder is taken as it is.
func TestVariableInTheConfigFolder(t *testing.T) {
	root := isolateConfig(t)
	t.Setenv("MUSHER_SAMPLE", "filled")
	t.Setenv("MUSHER_CONFIG_HOME", filepath.Join(root, "$MUSHER_SAMPLE", "${MUSHER_NOT_SET}x"))

	writeSample(t, root, "filled/x/config.yaml", "api: {url: https://filled}\n")
	writeSample(t, root, "$MUSHER_SAMPLE/${MUSHER_NOT_SET}x/config.yaml", "api: {url: https://as-it-is}\n")
	writeSample(t, root, "filled/x/profiles/p/config.yaml", "deploy: {size: filled}\n")
	writeSample(t, root, "$MUSHER_SAMPLE/${MUSHER_NOT_SET}x/profiles/p/config.yaml", "deploy: {size: as-it-is}\n")

	cfg := LoadWithOverrides(Overrides{Profile: "p"})
	if got, want := cfg.APIURL()+" "+cfg.DeploySize(), "https://filled as-it-is"; got != want {
		t.Errorf("read %s, want %s", got, want)
	}
}

// TestConfigFileModeAndLink: a file keeps its mode, a new one can be read by others, and
// a link, which is how people keep their files in a repository, stays one.
func TestConfigFileModeAndLink(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has neither these modes nor links for everybody")
	}

	dir := isolateConfig(t)
	path := filepath.Join(dir, "config.yaml")
	set := func() os.FileMode {
		t.Helper()

		if err := Load().Set("deploy.size", "small"); err != nil {
			t.Fatal(err)
		}

		info, err := os.Lstat(path)
		if err != nil {
			t.Fatal(err)
		}

		return info.Mode()
	}

	if got := set(); got != 0o644 {
		t.Errorf("a new file has mode %v", got)
	}

	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}

	if got := set(); got != 0o600 {
		t.Errorf("the file's mode became %v", got)
	}

	target := filepath.Join(t.TempDir(), "mine.yaml")
	if err := os.Rename(path, target); err != nil {
		t.Fatal(err)
	}

	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}

	if got := set(); got&os.ModeSymlink == 0 {
		t.Errorf("the link was replaced by a file with mode %v", got)
	}

	if got := Load().DeploySize(); got != "small" {
		t.Errorf("read %q through the link", got)
	}
}

func read(t *testing.T, given *sample, plain *Config) *reading {
	t.Helper()

	dir := isolateConfig(t)

	for name, content := range given.files {
		writeSample(t, dir, name, content)
	}

	for name, value := range given.env {
		t.Setenv(name, value)
	}

	logged := &levels{}
	before := slog.Default()

	slog.SetDefault(slog.New(logged))
	t.Cleanup(func() { slog.SetDefault(before) })

	cfg := LoadWithOverrides(given.flags)
	got := describe(cfg, plain)
	got.Logs = logged.seen

	if given.set == "-" {
		return got
	}

	key, value := given.set, given.value
	if key == "" {
		key, value = "deploy.size", "small"
	}

	own, err := cfg.dir()
	if err != nil {
		t.Fatal(err)
	}

	file := filepath.Join(own, "config.yaml")
	old, _ := os.ReadFile(file)
	failed := cfg.Set(key, value)
	now, _ := os.ReadFile(file)

	if failed != nil {
		if !bytes.Equal(old, now) {
			t.Errorf("the file was changed by a 'config set' that failed: %q", now)
		}

		got.SetFails = true

		return got
	}

	got.Written = string(now)

	if here := show(cfg.Get(key)); here != show(value) {
		t.Errorf("after setting %s to %s the same settings have %s", key, show(value), here)
	}

	if back := show(LoadWithOverrides(given.flags).Get(key)); back != show(value) {
		got.ReadBack = back
	}

	return got
}

// describe is all that a Config says and that plain, which has only the defaults, does not.
func describe(cfg, plain *Config) *reading {
	got := &reading{Get: map[string]string{}, Text: map[string]string{}, List: map[string]string{}, Used: map[string]string{}}

	for key, otherwise := range defaults {
		value := cfg.Get(key)
		if show(value) != show(otherwise) {
			got.Get[key] = show(value)
		}

		if text := cfg.GetString(key); text != fmt.Sprint(value) {
			got.Text[key] = text
		}

		if upper := cfg.Get(strings.ToUpper(key)); show(upper) != show(value) {
			got.Get[strings.ToUpper(key)] = show(upper)
		}
	}

	flatten("", cfg.All(), got.List)

	for key, otherwise := range defaults {
		switch value, ok := got.List[key]; {
		case !ok:
			got.List[key] = "(none)"
		case value == show(otherwise):
			delete(got.List, key)
		}
	}

	// 'config get' takes a group and an unknown key too.
	for _, key := range []string{"api", "context", "deploy", "foo", "foo.bar", "oci.registry_url"} {
		if value := show(cfg.Get(key)); value != show(plain.Get(key)) {
			got.Get[key] = value
		}
	}

	used, otherwise := usedBy(cfg), usedBy(plain)
	for key, value := range used {
		if value != otherwise[key] {
			got.Used[key] = value
		}
	}

	got.Retired = cfg.UnrecognizedKeys()

	return got
}

func usedBy(cfg *Config) map[string]string {
	return map[string]string{
		"API address":   cfg.APIURL(),
		"retries":       strconv.Itoa(cfg.APIRetries()),
		"certificates":  cfg.CACertFile(),
		"organization":  cfg.Organization(),
		"environment":   cfg.Environment(),
		"wait":          strconv.FormatBool(cfg.DeployWait()),
		"timeout":       cfg.DeployTimeout().String(),
		"size":          cfg.DeploySize(),
		"repository":    cfg.BuildRepository(),
		"platform":      cfg.BuildPlatform(),
		"BuildKit":      cfg.BuildKitHost(),
		"experimental":  strconv.FormatBool(cfg.Experimental()),
		"updates":       strconv.FormatBool(cfg.UpdateAutoApply()),
		"update checks": cfg.UpdateCheckInterval().String(),
		"scope":         fmt.Sprint(cfg.Scope()),
	}
}

func flatten(prefix string, settings map[string]any, into map[string]string) {
	for key, value := range settings {
		if nested, ok := value.(map[string]any); ok && len(nested) > 0 {
			flatten(prefix+key+".", nested, into)
		} else {
			into[prefix+key] = show(value)
		}
	}
}

// show is a value with its type, where text does not say it.
func show(value any) string {
	switch value := value.(type) {
	case nil:
		return "null"
	case string:
		return fmt.Sprintf("%q", value)
	case bool, int:
		return fmt.Sprint(value)
	default:
		return fmt.Sprintf("%T %v", value, value)
	}
}

func writeSample(t *testing.T, dir, name, content string) {
	t.Helper()

	path := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func encode(t *testing.T, value any) string {
	t.Helper()

	var text bytes.Buffer

	encoder := json.NewEncoder(&text)
	encoder.SetEscapeHTML(false)

	if err := encoder.Encode(value); err != nil {
		t.Fatal(err)
	}

	return strings.TrimSpace(text.String())
}

// levels is a log that keeps only how bad each thing was.
type levels struct{ seen []string }

func (*levels) Enabled(context.Context, slog.Level) bool { return true }

func (l *levels) Handle(_ context.Context, record slog.Record) error { //nolint:gocritic // slog.Handler has it so
	l.seen = append(l.seen, record.Level.String())

	return nil
}

func (l *levels) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *levels) WithGroup(string) slog.Handler      { return l }
