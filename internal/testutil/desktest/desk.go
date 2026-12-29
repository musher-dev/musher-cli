package desktest

import (
	"bytes"
	"encoding/json"
	"maps"
	"net/http"
	"slices"
	"strconv"

	"github.com/musher-dev/musher-cli/internal/client"
)

// desk is what the platform keeps of the one desk it has.
type desk struct {
	name  string
	items map[string]Object
	// open are the IDs of the open items, in order.
	open    []string
	writers []*writer
	// changed are the IDs of the items Musher changed itself, one for each change.
	changed []string
	lines   []Object
	refs    int
}

type writer struct {
	number             int
	list, holder, gone string
	// last is the line applied last, and results what became of the send it was in.
	last    any
	results []any
	synced  any
}

func (d *desk) current() *writer {
	if len(d.writers) > 0 && d.writers[len(d.writers)-1].gone == "" {
		return d.writers[len(d.writers)-1]
	}

	return nil
}

func (w *writer) response() any {
	if w == nil {
		return nil
	}

	return Object{"number": w.number, "holder": agent(w.holder), "claimedAt": now, "lastSyncedAt": w.synced, "limit": nil}
}

func agent(id string) any {
	if id == "" {
		return nil
	}

	return Object{"kind": "AGENT", "id": id}
}

func (p *Platform) list(r *http.Request) (status int, body any) {
	limit, start := len(p.desk.items), 0
	if asked, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil {
		limit = asked
	}

	if cursor, err := strconv.Atoi(r.URL.Query().Get("cursor")); err == nil {
		start = cursor
	}

	all := slices.Clone(p.desk.open)

	for _, id := range slices.Sorted(maps.Keys(p.desk.items)) {
		if p.desk.items[id]["phase"] == client.WorkClosed {
			all = append(all, id)
		}
	}

	end := min(start+limit, len(all))
	data := make([]any, 0, end-start)

	for _, id := range all[start:end] {
		data = append(data, p.desk.items[id])
	}

	meta := Object{"hasMore": end < len(all), "nextCursor": nil}
	if end < len(all) {
		meta["nextCursor"] = strconv.Itoa(end)
	}

	return http.StatusOK, Object{"data": data, "meta": meta, "writer": p.desk.current().response()}
}

func (p *Platform) get(ref string) (status int, body any) {
	for _, item := range p.desk.items {
		if item["ref"] == ref {
			return http.StatusOK, item
		}
	}

	return http.StatusNotFound, problem("not-found", nil)
}

func (p *Platform) claim(asked Object, holder string) (status int, body any) {
	current := p.desk.current()
	list := text(asked["listId"])

	if current == nil || current.list != list || current.holder != holder {
		if from := numberOf(asked["takeOverFrom"]); current != nil && int(from) != current.number {
			return http.StatusConflict, problem(client.SlugDeskHasWriter, Object{"writer": current.response()})
		}

		if current != nil {
			current.gone = client.WriterTakenOver
		}

		current = p.desk.claimed(list, holder)
	}

	answer := p.changes(asked)
	answer["number"], answer["after"], answer["heldByOthers"] = current.number, current.last, []any{}

	for _, id := range p.desk.open {
		if p.desk.isAnothers(p.desk.items[id], holder) {
			answer["heldByOthers"] = append(listOf(answer["heldByOthers"]), p.desk.items[id]["ref"])
		}
	}

	return http.StatusOK, answer
}

func (d *desk) claimed(list, holder string) *writer {
	next := &writer{number: len(d.writers) + 1, list: list, holder: holder}

	for _, earlier := range d.writers {
		if earlier.list == list {
			next.last, next.results = earlier.last, earlier.results
		}
	}

	d.writers = append(d.writers, next)

	return next
}

func (d *desk) isAnothers(item Object, holder string) bool {
	held := objectOf(item["holder"])

	return item["phase"] == client.WorkInProgress && held != nil && held["id"] != holder
}

// changes is the page of Musher's own changes after a cursor.
func (p *Platform) changes(asked Object) Object {
	start := cursorOf(asked)

	end := len(p.desk.changed)
	if p.PageSize > 0 {
		end = min(end, start+p.PageSize)
	}

	items := []any{}
	for _, id := range p.desk.changed[start:end] {
		items = append(items, p.desk.items[id])
	}

	return Object{"changes": items, "changesCursor": "c" + strconv.Itoa(end), "hasMoreChanges": end < len(p.desk.changed)}
}

func cursorOf(asked Object) int {
	cursor := text(asked["changesCursor"])
	if cursor == "" {
		return 0
	}

	start, err := strconv.Atoi(cursor[1:])
	if err != nil {
		panic(err) // this platform gave it out
	}

	return start
}

func (p *Platform) sync(asked Object, holder string) (status int, body any) {
	number := numberOf(asked["number"])
	list := text(asked["listId"])

	if int(number) < 1 || int(number) > len(p.desk.writers) {
		return http.StatusNotFound, problem("not-found", nil)
	}

	from := p.desk.writers[int(number)-1]

	switch {
	case from.list != list || from.holder != holder:
		return http.StatusNotFound, problem("not-found", nil)
	case from.gone != "":
		return http.StatusConflict, problem(client.SlugDeskWriterEnded, Object{"endedBecause": from.gone, "after": from.last})
	}

	lines := listOf(asked["lines"])

	if len(lines) == 0 || !same(markOf(lines[len(lines)-1]), from.last) {
		if !same(asked["after"], from.last) {
			return http.StatusConflict, problem(client.SlugWorklistOutOfStep, Object{"after": from.last})
		}

		p.apply(from, asked, lines)
	}

	answer := p.changes(asked)
	answer["number"], answer["applied"], answer["results"] = from.number, from.last, from.results

	if from.results == nil {
		answer["results"] = []any{}
	}

	return http.StatusOK, answer
}

func markOf(line any) any {
	object := objectOf(line)

	return Object{"sequence": object["sequence"], "operationId": object["id"]}
}

func same(one, other any) bool { return bytes.Equal(encode(one), encode(other)) }

func encode(value any) []byte {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err) // it came from JSON
	}

	return raw
}
