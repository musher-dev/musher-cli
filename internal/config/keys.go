package config

import (
	"fmt"
	"slices"
	"strings"
	"time"
)

// Key is a configuration key that a person may set.
type Key struct {
	Name string
	// Type is string, bool, int or duration.
	Type        string
	Default     string
	Description string
	// Env is the environment variable that wins over it.
	Env string
}

// descriptions says what each key of defaults sets, for the product docs.
var descriptions = map[string]string{
	"api.url":               "The address of the Musher API",
	"network.ca_cert_file":  "A PEM file of certificate authorities to accept as well as the system's",
	"context.organization":  "The organization to act in, by name, handle or ID",
	"context.environment":   "The environment to deploy into. Without one, Musher uses the organization's default",
	"deploy.wait":           "Whether musher deploy waits until the deployment is ready",
	"deploy.timeout":        "How long musher deploy waits. The deployment goes on after it",
	"deploy.size":           "The compute profile for an app that names none. Without one, Musher recommends one",
	"build.repository":      "The image repository to push to when the project names none",
	"build.platform":        "The platform images are built for",
	"build.buildkit_host":   "The address of a separate BuildKit server. It wins over MUSHER_BUILDKIT_HOST",
	"update.auto_apply":     "Whether a copy that the installer made updates itself",
	"update.check_interval": "How often to look for a new version",
}

// inert are the keys of defaults that are accepted and that nothing reads.
var inert = []string{"api.retries", "experimental"}

// Keys are the configuration keys, sorted by name.
func Keys() []Key {
	keys := make([]Key, 0, len(defaults))

	for name, value := range defaults {
		if slices.Contains(inert, name) {
			continue
		}

		keys = append(keys, Key{
			Name: name, Type: typeOf(value), Default: fmt.Sprint(value), Description: descriptions[name],
			Env: envPrefix + "_" + strings.ToUpper(strings.ReplaceAll(name, ".", "_")),
		})
	}

	slices.SortFunc(keys, func(a, b Key) int { return strings.Compare(a.Name, b.Name) })

	return keys
}

func typeOf(value any) string {
	if text, ok := value.(string); ok {
		if _, err := time.ParseDuration(text); err == nil {
			return "duration"
		}
	}

	return fmt.Sprintf("%T", value)
}
