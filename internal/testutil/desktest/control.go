package desktest

import (
	"maps"
	"slices"

	"github.com/musher-dev/musher-cli/internal/client"
)

// SetFault says what goes wrong with the nth request of an operation, counted from 1,
// from now on. Nil is nothing.
func (p *Platform) SetFault(fault func(operation string, count int) Fault) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.fault = fault
}

// Put writes an item on the platform, as a direct change of an agent there. Fields
// are those of the wire, and what is missing gets a value that is fit.
func (p *Platform) Put(holder string, fields Object) {
	p.mu.Lock()
	defer p.mu.Unlock()

	sent := Object{
		"title": "On Musher", "phase": client.WorkBacklog, "generation": 1.0, "ref": "w-aaaa", "addedAt": now, "updatedAt": now,
		"addedBy": Object{"name": "somebody", "role": "COORDINATOR"},
	}
	maps.Copy(sent, fields)

	switch sent["phase"] {
	case client.WorkInProgress:
		sent["holder"], sent["startedAt"] = Object{"name": Handle}, now
	case client.WorkClosed:
		sent["closedAt"] = now
	}

	p.desk.put(p.desk.items[text(sent["id"])], sent, holder)
}

// ChangeItself changes an item as Musher does when a staffing ends or a desk is
// closed, and tells the writer.
func (p *Platform) ChangeItself(ref string, fields Object) {
	p.mu.Lock()
	defer p.mu.Unlock()

	for id, item := range p.desk.items {
		if item["ref"] != ref {
			continue
		}

		maps.Copy(item, fields)

		if item["phase"] == client.WorkClosed {
			item["closedAt"] = now
		}

		item["generation"] = as[int](item["generation"]) + 1
		p.desk.place(item)
		p.desk.changed = append(p.desk.changed, id)
	}
}

// End ends the writer there is, for a reason.
func (p *Platform) End(because string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if current := p.desk.current(); current != nil {
		current.gone = because
	}
}

// ClaimAs makes somebody else's list the writer, whoever is.
func (p *Platform) ClaimAs(holder string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if current := p.desk.current(); current != nil {
		current.gone = client.WriterTakenOver
	}

	p.desk.claimed("0195f2a0-0000-7000-8000-0000000000e1", holder)
}

// HasWriter reports whether somebody keeps the worklist.
func (p *Platform) HasWriter() bool {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.desk.current() != nil
}

// Item is an item by its ref, or nil.
func (p *Platform) Item(ref string) Object {
	p.mu.Lock()
	defer p.mu.Unlock()

	for _, item := range p.desk.items {
		if item["ref"] == ref {
			return clone(item)
		}
	}

	return nil
}

// Open are the titles of the open items, in order.
func (p *Platform) Open() []string {
	p.mu.Lock()
	defer p.mu.Unlock()

	titles := make([]string, len(p.desk.open))
	for i, id := range p.desk.open {
		titles[i] = text(p.desk.items[id]["title"])
	}

	return titles
}

// Lines are the actions of the log that was applied, each once.
func (p *Platform) Lines() []string {
	p.mu.Lock()
	defer p.mu.Unlock()

	actions := make([]string, len(p.desk.lines))
	for i, line := range p.desk.lines {
		actions[i] = text(line["action"])
	}

	return actions
}

// Sends are the sends that were applied, as they came.
func (p *Platform) Sends() []Object {
	p.mu.Lock()
	defer p.mu.Unlock()

	return slices.Clone(p.sends)
}

// Count is how many requests an operation had.
func (p *Platform) Count(operation string) int {
	p.mu.Lock()
	defer p.mu.Unlock()

	return p.counts[operation]
}

// ForgetLine makes the line applied last one that no list has, as if the list had
// been put back from a backup since.
func (p *Platform) ForgetLine() {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.desk.current().last = Object{"sequence": 7, "operationId": "0195f2a0-0000-7000-8000-0000000000ee"}
}

// RenameDesk gives the desk another name. Its handle stays.
func (p *Platform) RenameDesk(name string) {
	p.mu.Lock()
	defer p.mu.Unlock()

	p.desk.name = name
}
