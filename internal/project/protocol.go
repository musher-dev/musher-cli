package project

import (
	"embed"
	"encoding/json"
	"io/fs"
	"path"
	"sync"

	clierrors "github.com/musher-dev/musher-cli/internal/errors"
)

// protocolFiles is the protocol registry of the vendored component
// specification (component v2 §6.4), one file for each protocol.
//
//go:embed protocols/*.json
var protocolFiles embed.FS

// protocolMember is a value a connection of a protocol holds.
type protocolMember struct {
	Name     string `json:"name"`
	Role     string `json:"role"`
	Presence string `json:"presence"`
	Default  any    `json:"default"`
	Schema   struct {
		Type string `json:"type"`
	} `json:"schema"`
	Sensitive bool `json:"sensitive"`
}

// derived says that resolution composes the member, so nothing supplies it.
func (m *protocolMember) derived() bool {
	return m.Presence == "derived"
}

// guaranteed says that every connection of the protocol holds the member.
func (m *protocolMember) guaranteed() bool {
	return m.Presence != "optional" || m.Default != nil
}

type protocol struct {
	ID      string            `json:"id"`
	Members []*protocolMember `json:"members"`
}

// member finds a member by name, or nil. A nil protocol has none.
func (p *protocol) member(name string) *protocolMember {
	if p == nil {
		return nil
	}

	for _, member := range p.Members {
		if member.Name == name {
			return member
		}
	}

	return nil
}

var protocols = sync.OnceValues(func() (map[string]*protocol, error) {
	found := map[string]*protocol{}

	names, err := fs.Glob(protocolFiles, "protocols/*.json")
	if err != nil {
		return nil, clierrors.Errorf("list the connection protocols: %w", err)
	}

	for _, name := range names {
		raw, err := protocolFiles.ReadFile(name)
		if err != nil {
			return nil, clierrors.Errorf("read the connection protocol %s: %w", path.Base(name), err)
		}

		read := &protocol{}
		if err := json.Unmarshal(raw, read); err != nil {
			return nil, clierrors.Errorf("parse the connection protocol %s: %w", path.Base(name), err)
		}

		found[read.ID] = read
	}

	return found, nil
})
