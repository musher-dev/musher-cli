package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	// Not gopkg.in/yaml.v3, which reads a project's files: viper read with this one, which is
	// maintained, and the other one panics on some broken files.
	"go.yaml.in/yaml/v3"

	"github.com/musher-dev/musher-cli/internal/env"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

// settings are the values of the configuration, in layers: what was set, then the
// environment, then the files, then the defaults.
//
// They read a file as viper 1.21 did, which the CLI used until musher-cli#331, oddities
// included: somebody may have such a file, and its meaning must not change. Each rule
// here that looks odd has a sample in testdata/samples.json. Keys are case-insensitive,
// and all maps in the layers have lower-case keys.
type settings struct {
	set, file, defaults map[string]any
	// env says that a variable wins over the files.
	env bool
}

// fileEndings are those that a config file may have, in the order in which they are
// looked for. The content is YAML all the same.
var fileEndings = []string{
	".json", ".toml", ".yaml", ".yml", ".properties", ".props", ".prop", ".hcl", ".tfvars", ".dotenv", ".env", ".ini", "",
}

func newSettings() *settings {
	s := &settings{set: map[string]any{}, file: map[string]any{}, defaults: map[string]any{}, env: true}
	for key, value := range defaults {
		put(s.defaults, key, value)
	}

	return s
}

// findFile is the config file of a folder, or "" when it has none.
func findFile(dir string) string {
	for _, ending := range fileEndings {
		path := filepath.Join(dir, configFileName+ending)
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			return path
		}
	}

	return ""
}

// readFile reads a config file. A file that is not there is an empty one.
func readFile(path string) (map[string]any, error) {
	content, err := safeio.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return map[string]any{}, nil
	}

	if err != nil {
		return nil, repoerrors.Errorf("read config file: %w", err)
	}

	var read map[string]any
	if err := yaml.Unmarshal(content, &read); err != nil {
		return nil, repoerrors.Errorf("read config file %s: %w", path, err)
	}

	lowered := make(map[string]any, len(read))
	lowerInto(lowered, read)

	return lowered, nil
}

// writeFile writes a whole config file. Every one is read as YAML, whatever its name ends
// with, and JSON is YAML too.
func writeFile(path string, values map[string]any) error {
	encode := yaml.Marshal
	if filepath.Ext(path) == ".json" {
		encode = func(value any) ([]byte, error) { return json.MarshalIndent(value, "", "  ") }
	}

	content, err := encode(values)
	if err != nil {
		return repoerrors.Errorf("encode config file: %w", err)
	}

	// Not by a new file in its place: this one may be a link, and keeps its mode.
	if err := os.WriteFile(path, content, 0o644); err != nil { //nolint:gosec // it holds no secret, and others could read it before
		return repoerrors.Errorf("write config file: %w", err)
	}

	return nil
}

// get is the value of a key, or nil. A layer that has a value where the key needs a group,
// such as text at api for api.url, hides the layers below it.
func (s *settings) get(key string) any {
	path := strings.Split(strings.ToLower(key), ".")

	if value := walk(s.set, path); value != nil {
		return value
	} else if hides(s.set, path) {
		return nil
	}

	if s.env {
		for length := len(path); length > 0; length-- {
			if value := env.Get(variableOf(path[:length])); value != "" && length == len(path) {
				return value
			} else if value != "" {
				return nil
			}
		}
	}

	if value := search(s.file, path); value != nil {
		return value
	} else if hides(s.file, path) {
		return nil
	}

	return walk(s.defaults, path)
}

func variableOf(path []string) string {
	return envPrefix + "_" + strings.ToUpper(strings.ReplaceAll(strings.Join(path, "_"), ".", "_"))
}

// all are the settings that have a value, as groups in groups.
func (s *settings) all() map[string]any {
	keys := map[string]bool{}
	for _, layer := range []map[string]any{s.set, s.file, s.defaults} {
		collectKeys(layer, "", keys)
	}

	found := map[string]any{}

	// Sorted, so that a key which is also a group of another one always gives way. 'config
	// get' still has its value, which a tree has no room for: viper said one or the other.
	for _, key := range slices.Sorted(maps.Keys(keys)) {
		if value := s.get(key); value != nil {
			// A copy: what comes next may go into it, and must not get into a layer.
			put(found, key, lower(value))
		}
	}

	return found
}

// collectKeys adds the keys of a layer, unless a layer above has a value where this one
// has a group.
func collectKeys(layer map[string]any, prefix string, keys map[string]bool) {
	// Sorted: of a key with its dots and the same one in a group, chance must not choose.
	for _, name := range slices.Sorted(maps.Keys(layer)) {
		key := prefix + name

		if group, ok := layer[name].(map[string]any); !ok {
			keys[key] = true
		} else if !keys[key] {
			collectKeys(group, key+".", keys)
		}
	}
}

// put sets one key in a layer, and makes the groups it needs.
func put(layer map[string]any, key string, value any) {
	path := strings.Split(strings.ToLower(key), ".")
	last := len(path) - 1

	for _, name := range path[:last] {
		group, ok := layer[name].(map[string]any)
		if !ok {
			group = map[string]any{}
			layer[name] = group
		}

		layer = group
	}

	layer[path[last]] = value
}

// walk goes down the groups of a layer, or gives nil.
func walk(layer map[string]any, path []string) any {
	var value any = layer

	for _, name := range path {
		group, ok := value.(map[string]any)
		if !ok {
			return nil
		}

		value = group[name]
	}

	return value
}

// hides reports whether a layer has a value on the way to a key.
func hides(layer map[string]any, path []string) bool {
	for length := 1; length < len(path); length++ {
		value := walk(layer, path[:length])
		if value == nil {
			return false
		}

		if _, ok := value.(map[string]any); !ok {
			return true
		}
	}

	return false
}

// search is walk for a file, in which a key may also be written with its dots: api.url on
// one line. That wins over the group. A number in the path counts in a list.
func search(within any, path []string) any {
	if len(path) == 0 {
		return within
	}

	for length := len(path); length > 0; length-- {
		var next any

		name := strings.Join(path[:length], ".")

		switch within := within.(type) {
		case map[string]any:
			next = within[name]
		case []any:
			if index, err := strconv.Atoi(name); err == nil && index >= 0 && index < len(within) {
				next = within[index]
			}
		}

		if value := search(next, path[length:]); value != nil {
			return value
		}
	}

	return nil
}

// merge lays a profile's file over the base file. A group stays one: a value that the
// profile has in its place counts for nothing.
func merge(base, over map[string]any) {
	for key, value := range over {
		group, ok := base[key].(map[string]any)
		if !ok {
			base[key] = value

			continue
		}

		if inner, ok := value.(map[string]any); ok {
			merge(group, inner)
		}
	}
}

// lowerInto copies a group with its keys in lower case, and all groups in it. Of two
// spellings of one key, the one with capitals wins.
func lowerInto(into, group map[string]any) {
	capitals := make([]string, 0, len(group))

	for key, value := range group {
		if key != strings.ToLower(key) {
			capitals = append(capitals, key)
		} else {
			into[key] = lower(value)
		}
	}

	slices.Sort(capitals)

	for _, key := range capitals {
		into[strings.ToLower(key)] = lower(group[key])
	}
}

func lower(value any) any {
	switch value := value.(type) {
	case map[string]any:
		lowered := make(map[string]any, len(value))
		lowerInto(lowered, value)

		return lowered
	case map[any]any:
		named := make(map[string]any, len(value))
		for key, inner := range value {
			// Of a number and the same as text, such as 1 and "1", the text wins.
			if name, isText := key.(string); isText {
				named[name] = inner
			} else if _, taken := value[toText(key)]; !taken {
				named[toText(key)] = inner
			}
		}

		return lower(named)
	case []any:
		lowered := make([]any, len(value))
		for index := range value {
			lowered[index] = lower(value[index])
		}

		return lowered
	default:
		return value
	}
}

// toText is a value as text. A group and a list have none.
func toText(value any) string {
	switch value := value.(type) {
	case string:
		return value
	case bool, int, int64, uint64:
		return fmt.Sprint(value)
	case float64:
		return strconv.FormatFloat(value, 'f', -1, 64)
	case fmt.Stringer:
		return value.String()
	default:
		return ""
	}
}

// toNumber is a value as a whole number, and 0 for what is none. Text may have a fraction,
// which is cut off, and then both parts must be plain digits. Without a fraction, 0x1F and
// 1_000 count too.
func toNumber(value any) int {
	switch value := value.(type) {
	case int:
		return value
	case int64:
		return int(value)
	case uint64:
		return int(value)
	case float64:
		return int(value)
	case bool:
		if value {
			return 1
		}
	case string:
		whole, fraction, found := strings.Cut(value, ".")
		if found && (!isDigits(strings.TrimLeft(whole, "+-")) || !isDigits(fraction)) {
			return 0
		}

		number, err := strconv.ParseInt(whole, 0, 0)
		if err != nil {
			return 0
		}

		return int(number)
	}

	return 0
}

func isDigits(text string) bool {
	return strings.Trim(text, "0123456789") == ""
}

// toBool is a value as yes or no, and no for what is neither.
func toBool(value any) bool {
	switch value := value.(type) {
	case bool:
		return value
	case int:
		return value != 0
	case int64:
		return value != 0
	case uint64:
		return value != 0
	case float64:
		return value != 0
	case string:
		yes, err := strconv.ParseBool(value)

		return err == nil && yes
	default:
		return false
	}
}
