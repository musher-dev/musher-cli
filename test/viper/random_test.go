package viper

import (
	"flag"
	"fmt"
	"log/slog"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/spf13/viper"

	"github.com/musher-dev/musher-cli/internal/config"
)

var files = flag.Int("files", 12000, "how many random files to compare")

// names and values are what the random files are made of: real settings, and what is odd.
var (
	names = []string{
		"api", "url", "retries", "context", "organization", "deploy", "size", "wait", "Deploy", "API", "URL", "foo", "Bar",
		"0", "1", "api.url", "deploy.wait", "deploy.size", "context.organization", "foo.bar", "foo.0", "experimental",
		"Foo.Bar.baz", "update", "auto_apply", "a.b.c",
	}
	values = []string{
		"x", "https://x", "1", "0", "-3", "07", "0x1F", "1.5", "1e3", "true", "false", "no", "yes", `"false"`, `"1"`, `" 2"`,
		`"2.9"`, `"-.5"`, `"+"`, `"1.2.3"`, `"0b11"`, `"1_000"`, `"1_000.5"`, `"0x1F.5"`, `"017.5"`, `"08.5"`, `"5."`, `"."`,
		`"1e3"`, `"--5"`, `"--5.5"`, `"+-5.5"`, "null", "~", "", "2026-01-02", "15m", `""`, "18446744073709551615",
		"99999999999999999999", "!!str 5", "!!binary aGk=", "{}", "[]", "0o17", "12:30", "=", `"T"`, "+5",
		"9223372036854775808", "!!float 3",
	}
	variables = []string{
		"MUSHER_API", "MUSHER_API_URL", "MUSHER_DEPLOY_WAIT", "MUSHER_FOO", "MUSHER_FOO_BAR", "MUSHER_API_RETRIES",
	}
	asked = append([]string{
		"foo.bar.baz", "foo.bar", "foo", "api", "context", "deploy", "deploy.size.0", "deploy.size.0.url", "foo.0", "foo.1",
		"0", "a.b.c", "a", "API.URL", "deploy.size.bar", "api.url.foo.0",
	}, names...)
)

// TestRandomFilesAreReadAlike compares each random file until one answer of viper is ours.
func TestRandomFilesAreReadAlike(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("MUSHER_CONFIG_HOME", dir)
	slog.SetDefault(slog.New(slog.DiscardHandler)) // many of the files are broken

	for _, name := range variables {
		t.Setenv(name, "") // so that the defaults are read without them
	}

	defaults := flat("", config.Load().All(), map[string]any{})
	path := filepath.Join(dir, "config.yaml")

	var same, byChance, different int

	for seed := range *files {
		random := rand.New(rand.NewSource(int64(seed)))
		base, over, profile := group(random, 0), "", ""

		if random.Intn(2) == 0 {
			profile, over = "p", group(random, 0)
			write(t, filepath.Join(dir, "profiles", "p", "config.yaml"), over)
		}

		for _, name := range variables {
			value := ""
			if random.Intn(8) == 0 {
				value = strings.Trim(values[random.Intn(len(values))], `"`)
			}

			t.Setenv(name, value)
		}

		write(t, path, base)

		ours := func() string {
			cfg := config.LoadWithOverrides(config.Overrides{Profile: profile})

			return said(cfg.Get, cfg.GetString, cfg.GetInt, cfg.All) +
				fmt.Sprint(cfg.DeployWait(), cfg.Experimental(), cfg.UpdateAutoApply())
		}
		theirs := func() string {
			v := read(dir, profile, defaults)

			return said(v.Get, v.GetString, v.GetInt, v.AllSettings) +
				fmt.Sprint(v.GetBool("deploy.wait"), v.GetBool("experimental"), v.GetBool("update.auto_apply"))
		}

		got := ours()
		for range 5 {
			if ours() != got {
				t.Errorf("seed %d: we read it in two ways\nbase %s\nprofile %s", seed, base, over)
			}
		}

		key := names[random.Intn(len(names))]
		ourFile := func() string {
			write(t, path, base)
			return after(t, path, config.Load().Set(key, "new"))
		}
		theirFile := func() string {
			write(t, path, base)

			v := viper.New()
			v.SetConfigFile(path)

			err := v.ReadInConfig()
			if err == nil {
				v.Set(key, "new")
				err = v.WriteConfig()
			}

			return after(t, path, err)
		}

		// viper's file is read under no profile, so the values are compared first.
		readings, found := tries(got, theirs)
		if !found {
			different++

			t.Errorf("seed %d\nbase %s\nprofile %s\nours   %s\nviper's %s", seed, base, over, got, theirs())

			continue
		}

		wrote := ourFile()

		writings, found := tries(wrote, theirFile)
		if !found {
			different++

			t.Errorf("seed %d, set %s\nbase %s\nours   %q\nviper's %q", seed, key, base, wrote, theirFile())

			continue
		}

		if readings+writings > 2 {
			byChance++
		} else {
			same++
		}
	}

	t.Logf("%d files: %d the same at once, %d one of the answers that viper gives by chance, %d different",
		*files, same, byChance, different)
}

// tries asks viper until it says what we do, and how often that took. It gives up early when
// viper always says the same.
func tries(want string, ask func() string) (int, bool) {
	first, varies := "", false

	for try := range 60000 {
		got := ask()
		if got == want {
			return try + 1, true
		}

		if try == 0 {
			first = got
		} else if got != first {
			varies = true
		}

		if try == 300 && !varies {
			break
		}
	}

	return 0, false
}

// read is how the CLI used viper.
func read(dir, profile string, defaults map[string]any) *viper.Viper {
	v := viper.New()
	for key, value := range defaults {
		v.SetDefault(key, value)
	}

	v.AddConfigPath(dir)
	v.SetConfigName("config")
	v.SetConfigType("yaml")
	v.SetEnvPrefix("MUSHER")
	v.SetEnvKeyReplacer(strings.NewReplacer(".", "_"))
	v.AutomaticEnv()

	_ = v.ReadInConfig() // a broken file counts for nothing, as in the CLI

	if profile != "" {
		v.SetConfigFile(filepath.Join(dir, "profiles", profile, "config.yaml"))
		_ = v.MergeInConfig()
	}

	return v
}

func said(get func(string) any, text func(string) string, number func(string) int, all func() map[string]any) string {
	var out strings.Builder
	for _, key := range asked {
		fmt.Fprintf(&out, "%s=%#v|%q|%d\n", key, get(key), text(key), number(key))
	}

	fmt.Fprintf(&out, "all=%#v\n", all())

	return out.String()
}

func after(t *testing.T, path string, failed error) string {
	t.Helper()

	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	return fmt.Sprintf("failed: %t\n%s", failed != nil, content)
}

func flat(prefix string, group, into map[string]any) map[string]any {
	for key, value := range group {
		if inner, ok := value.(map[string]any); ok {
			flat(prefix+key+".", inner, into)
		} else {
			into[prefix+key] = value
		}
	}

	return into
}

func value(random *rand.Rand, depth int) string {
	switch kind := random.Intn(10); {
	case kind < 4 && depth < 4:
		return group(random, depth+1)
	case kind == 4 && depth < 4:
		var items []string
		for range random.Intn(3) {
			items = append(items, value(random, depth+1))
		}

		return "[" + strings.Join(items, ", ") + "]"
	default:
		return values[random.Intn(len(values))]
	}
}

func group(random *rand.Rand, depth int) string {
	var seen, items []string

	for range random.Intn(5) {
		name := names[random.Intn(len(names))]
		if !slices.Contains(seen, name) {
			seen = append(seen, name)
			items = append(items, name+": "+value(random, depth))
		}
	}

	return "{" + strings.Join(items, ", ") + "}"
}

func write(t *testing.T, path, content string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}
