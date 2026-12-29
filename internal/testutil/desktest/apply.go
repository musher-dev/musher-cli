package desktest

import (
	"encoding/json"
	"maps"
	"slices"
	"strconv"

	"github.com/musher-dev/musher-cli/internal/client"
)

// apply is the platform's judgment of a send, item by item.
func (p *Platform) apply(from *writer, asked Object, lines []any) {
	entries := listOf(asked["workItems"])

	p.holdLimits(asked, lines, entries)
	p.sends = append(p.sends, asked)

	from.results, from.synced = []any{}, now

	about := map[any][]Object{}

	for _, sent := range lines {
		line := objectOf(sent)
		about[line["itemId"]] = append(about[line["itemId"]], line)
		p.desk.lines = append(p.desk.lines, line)
		from.last = markOf(line)
	}

	for _, each := range entries {
		entry := objectOf(each)
		sent := objectOf(entry["item"])

		from.results = append(from.results, p.applyItem(from, sent, entry["reopens"], about[sent["id"]], cursorOf(asked)))
	}

	if order := listOf(asked["order"]); order != nil {
		slices.SortStableFunc(p.desk.open, func(a, b string) int { return placeOf(order, a) - placeOf(order, b) })
	}

	for place, id := range p.desk.open {
		p.desk.items[id]["place"] = place + 1
	}
}

func placeOf(order []any, id string) int {
	if place := slices.Index(order, any(id)); place >= 0 {
		return place
	}

	return len(order)
}

func (p *Platform) holdLimits(asked Object, lines, entries []any) {
	order := listOf(asked["order"])

	if len(lines) > client.MaxSentLines || len(entries) > client.MaxSentItems || len(order) > client.MaxSentOrder {
		p.Errorf("a send has %d lines, %d items and an order of %d", len(lines), len(entries), len(order))
	}

	last := 0.0
	if after := objectOf(asked["after"]); after != nil {
		last = numberOf(after["sequence"])
	}

	for _, sent := range lines {
		sequence := numberOf(objectOf(sent)["sequence"])
		if sequence <= last {
			p.Errorf("line %v comes after %v", sequence, last)
		}

		last = sequence
	}
}

// applyItem is the platform's SendingToDesk, for one item.
func (p *Platform) applyItem(from *writer, sent Object, reopens any, lines []Object, told int) any {
	id := text(sent["id"])
	here, isBySource := p.find(id, sent)
	result := Object{"itemId": id, "id": nil, "ref": nil, "generation": nil, "refused": nil, "detail": nil, "current": nil}

	refuse := func(why, detail string) any {
		result["refused"] = why
		if detail != "" {
			result["detail"] = detail
		}

		if here != nil {
			result["current"] = clone(here)
		}

		return result
	}

	switch {
	case here != nil && here["phase"] == client.WorkClosed && !p.reopens(here, reopens):
		if sent["phase"] != client.WorkClosed || sent["outcome"] != here["outcome"] {
			if isBySource {
				return refuse("SOURCE_TAKEN", "")
			}

			return refuse("CLOSED", "")
		}
	case here != nil && p.desk.isAnothers(here, from.holder):
		return refuse("HELD_BY_ANOTHER", "")
	case here != nil && told < len(p.desk.changed) && slices.Contains(p.desk.changed[told:], text(here["id"])):
		return refuse("CHANGED_THERE", "")
	case len(lines) == 0:
		return refuse("INVALID", "lines must hold a line of the item")
	case sent["title"] == Invalid:
		return refuse("INVALID", "title must be one line")
	default:
		here = p.desk.put(here, sent, from.holder)
	}

	result["id"], result["ref"], result["generation"] = here["id"], here["ref"], here["generation"]

	return result
}

// Invalid is a title this platform refuses, as if it broke a rule only it has.
const Invalid = "Refused by Musher"

func (p *Platform) reopens(here Object, generation any) bool {
	return same(generation, here["generation"]) && slices.ContainsFunc(p.desk.lines, func(line Object) bool {
		arguments := objectOf(line["arguments"])

		return line["action"] == "reopen" || line["action"] == "add" && arguments["reopen"] == true
	})
}

func (p *Platform) find(id string, sent Object) (here Object, isBySource bool) {
	if item, isThere := p.desk.items[id]; isThere {
		return item, false
	}

	source := objectOf(sent["source"])
	if source == nil {
		return nil, false
	}

	for _, item := range p.desk.items {
		if theirs := objectOf(item["source"]); theirs != nil &&
			theirs["system"] == source["system"] && theirs["externalId"] == source["externalId"] {
			return item, true
		}
	}

	return nil, false
}

// put writes a sent item over the one here, or adds it.
func (d *desk) put(here, sent Object, holder string) Object {
	next := Object{}

	for _, name := range []string{
		"title", "phase", "summary", "standing", "notes", "outcome", "result", "shapedAt", "startedAt", "closedAt", "updatedAt",
	} {
		next[name] = sent[name]
	}

	next["links"], next["checks"], next["blocks"] = parts(sent["links"], "link", "label"),
		parts(sent["checks"], "id", "sentence", "state", "evidence", "evidenceLink", "reason"),
		parts(sent["blocks"], "id", "reason", "note", "link", "item", "since")

	next["source"] = nil
	if source := objectOf(sent["source"]); source != nil {
		next["source"] = parts([]any{source}, "system", "externalId", "title", "link", "priority", "state", "readAt")[0]
	}

	next["holder"], next["heldAs"], next["delegate"] = nil, nil, nil

	if held := objectOf(sent["holder"]); held != nil {
		next["holder"], next["heldAs"] = agent(holder), held["name"]
	}

	if delegate := objectOf(sent["delegate"]); delegate != nil {
		next["delegate"] = delegate["name"]
	}

	added := objectOf(sent["addedBy"])
	next["addedBy"], next["addedByName"], next["addedAs"], next["addedAt"] = agent(holder), added["name"], added["role"], sent["addedAt"]

	if here == nil {
		here = Object{"id": sent["id"], "ref": d.freeRef(text(sent["ref"])), "generation": 0, "deskId": Desk}
		d.items[text(sent["id"])] = here
	}

	generation := numberOf(sent["generation"])
	next["generation"] = max(int(generation), as[int](here["generation"])+1)

	maps.Copy(here, next)

	d.place(here)

	return here
}

func (d *desk) place(item Object) {
	id := text(item["id"])
	isListed := slices.Contains(d.open, id)

	switch isOpen := item["phase"] != client.WorkClosed; {
	case isOpen && !isListed:
		d.open = append(d.open, id)
	case !isOpen && isListed:
		d.open = slices.DeleteFunc(d.open, func(other string) bool { return other == id })
	}

	item["place"] = nil
	if place := slices.Index(d.open, id); place >= 0 {
		item["place"] = place + 1
	}
}

func (d *desk) freeRef(wanted string) string {
	for _, item := range d.items {
		if item["ref"] == wanted {
			d.refs++

			return "w-zzz" + strconv.Itoa(d.refs)
		}
	}

	return wanted
}

// as is a value from JSON, or the zero value when it is something else.
func as[T any](value any) T {
	if typed, isOne := value.(T); isOne {
		return typed
	}

	return *new(T)
}

func listOf(value any) []any     { return as[[]any](value) }
func objectOf(value any) Object  { return as[Object](value) }
func numberOf(value any) float64 { return as[float64](value) }
func text(value any) string      { return as[string](value) }

// parts are objects with these fields, and null for what is missing.
func parts(from any, names ...string) []any {
	list := listOf(from)
	made := make([]any, len(list))

	for i := range list {
		object := objectOf(list[i])
		part := Object{}

		for _, name := range names {
			part[name] = object[name]
		}

		made[i] = part
	}

	return made
}

func clone(object Object) (copied Object) {
	if err := json.Unmarshal(encode(object), &copied); err != nil {
		panic(err) // it was encoded just now
	}

	return copied
}
