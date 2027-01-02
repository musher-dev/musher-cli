package platform

import (
	"slices"
	"strings"

	"github.com/musher-dev/musher-cli/internal/client"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// KeyAsk is a key that an agent's spec asks for. Its texts are the spec's own.
type KeyAsk struct {
	// Name is what the agent reads the key as.
	Name string
	// System is the service it is for, or "".
	System string
	// Purpose is why, or "".
	Purpose    string
	IsRequired bool
	// IsLeft is whether the agent lacks it, or the one it has does not work.
	IsLeft bool
}

// KeyPlan is the keys that an agent is about to be given.
type KeyPlan struct {
	// Asks are the keys that the agent's spec asks for, the ones its job needs first.
	Asks []KeyAsk

	// of is the agent's name.
	of string
	// hasSpec is whether it has one. An agent without takes any key.
	hasSpec bool
	keys    []client.StartingKey
}

// askedIn reads the keys that an agent's setup names.
func askedIn(setup *client.AgentSetup) []KeyAsk {
	var asks []KeyAsk

	for index := range setup.Steps {
		if step := &setup.Steps[index]; step.Kind == client.SetupCredential {
			asks = append(asks, KeyAsk{
				Name: step.Subject, System: orEmpty(step.System), Purpose: orEmpty(step.Purpose), IsRequired: step.IsRequired,
				IsLeft: step.Status == client.SetupToDo || step.Status == client.SetupNotWorking,
			})
		}
	}

	slices.SortStableFunc(asks, func(one, other KeyAsk) int {
		switch {
		case one.IsRequired == other.IsRequired:
			return 0
		case one.IsRequired:
			return -1
		default:
			return 1
		}
	})

	return asks
}

func orEmpty(text *string) string {
	if text == nil {
		return ""
	}

	return *text
}

// CheckKey refuses a key that the agent's spec does not ask for, which is most likely misspelled.
func (p *KeyPlan) CheckKey(name string) error {
	if !p.hasSpec || slices.ContainsFunc(p.Asks, func(ask KeyAsk) bool { return ask.Name == name }) {
		return nil
	}

	names := make([]string, 0, len(p.Asks))
	for index := range p.Asks {
		names = append(names, wording.Printable(p.Asks[index].Name))
	}

	hint := "Its spec asks for no key"
	if len(names) > 0 {
		hint = "It asks for: " + strings.Join(names, ", ")
	}

	return clierrors.UsageFailure(p.of+"'s spec asks for no key named "+name, hint)
}

// Give has the agent get a key. An empty one is as good as none.
func (p *KeyPlan) Give(name, value string) {
	if value == "" {
		return
	}

	key := client.StartingKey{EnvironmentVariable: name, Value: value}

	for index := range p.Asks {
		if p.Asks[index].Name == name {
			key.Service = p.Asks[index].System
		}
	}

	p.keys = append(p.keys, key)
}

// Given are the names of the keys it gets.
func (p *KeyPlan) Given() []string {
	names := make([]string, 0, len(p.keys))
	for index := range p.keys {
		names = append(names, p.keys[index].EnvironmentVariable)
	}

	return names
}
