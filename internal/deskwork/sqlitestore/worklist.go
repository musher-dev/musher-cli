package sqlitestore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/musher-dev/musher-cli/internal/deskwork"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// worklist is one desk's list inside a transaction. It implements
// deskwork.Writer, and so deskwork.Reader.
type worklist struct {
	tx   *sql.Tx
	desk string
	// version is the file's, as this transaction has it.
	version int
}

func (w *worklist) Item(ctx context.Context, ref string) (item *deskwork.Item, found bool, err error) {
	return decodeRow(w.tx.QueryRowContext(ctx,
		"SELECT document FROM items WHERE desk = ? AND ref = ?", w.desk, ref))
}

func (w *worklist) ItemBySource(ctx context.Context, system, externalID string) (item *deskwork.Item, found bool, err error) {
	return decodeRow(w.tx.QueryRowContext(ctx,
		"SELECT document FROM items WHERE desk = ? AND source_system = ? AND source_external_id = ?", w.desk, system, externalID))
}

func decodeRow(row *sql.Row) (item *deskwork.Item, found bool, err error) {
	var document string

	err = row.Scan(&document)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, false, nil
	case err != nil:
		return nil, false, repoerrors.Errorf("read a work item: %w", err)
	}

	decoded, err := decode(document)

	return &decoded, err == nil, err
}

func decode(document string) (item deskwork.Item, err error) {
	if err := json.Unmarshal([]byte(document), &item); err != nil {
		return item, repoerrors.Errorf("read a work item: %w", err)
	}

	return item, nil
}

func scanItem(rows *sql.Rows) (item deskwork.Item, err error) {
	var document string

	if err := rows.Scan(&document); err != nil {
		return item, repoerrors.Errorf("read a work item: %w", err)
	}

	return decode(document)
}

func (w *worklist) Open(ctx context.Context) ([]deskwork.Item, error) {
	rows, err := w.tx.QueryContext(ctx,
		"SELECT document FROM items WHERE desk = ? AND position IS NOT NULL ORDER BY position", w.desk)
	if err != nil {
		return nil, repoerrors.Errorf("read the worklist: %w", err)
	}

	return collect(rows, scanItem)
}

func (w *worklist) Closed(ctx context.Context, limit int) (items []deskwork.Item, more int, err error) {
	ask := limit
	if limit == 0 {
		ask = -1 // no limit, to SQLite
	}

	total := 0
	if err = w.tx.QueryRowContext(ctx,
		"SELECT count(*) FROM items WHERE desk = ? AND closed_order IS NOT NULL", w.desk).Scan(&total); err != nil {
		return nil, 0, repoerrors.Errorf("count the closed work: %w", err)
	}

	rows, err := w.tx.QueryContext(ctx,
		`SELECT document FROM items WHERE desk = ? AND closed_order IS NOT NULL
		ORDER BY closed_order DESC LIMIT ?`, w.desk, ask)
	if err != nil {
		return nil, 0, repoerrors.Errorf("read the closed work: %w", err)
	}

	items, err = collect(rows, scanItem)

	return items, total - len(items), err
}

func (w *worklist) Limit(ctx context.Context) (int, error) {
	var limit sql.NullInt64

	err := w.tx.QueryRowContext(ctx, "SELECT progress_limit FROM worklists WHERE desk = ?", w.desk).Scan(&limit)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return 0, repoerrors.Errorf("read the worklist's limit: %w", err)
	}

	return int(limit.Int64), nil
}

func (w *worklist) SetLimit(ctx context.Context, limit int) error {
	if _, err := w.tx.ExecContext(ctx, "UPDATE worklists SET progress_limit = ? WHERE desk = ?", limit, w.desk); err != nil {
		return repoerrors.Errorf("save the worklist's limit: %w", err)
	}

	return nil
}

func (w *worklist) History(ctx context.Context, ref string) ([]deskwork.Operation, error) {
	rows, err := w.tx.QueryContext(ctx,
		`SELECT id, action, arguments, actor_name, actor_role, at, generation
		FROM operations WHERE desk = ? AND ref IS ? ORDER BY seq`, w.desk, optional(ref))
	if err != nil {
		return nil, repoerrors.Errorf("read the log: %w", err)
	}

	return collect(rows, func(rows *sql.Rows) (deskwork.Operation, error) {
		var (
			done       = deskwork.Operation{Ref: ref}
			arguments  string
			at         int64
			generation sql.NullInt64
		)

		err := rows.Scan(&done.ID, &done.Action, &arguments, &done.Actor.Name, &done.Actor.Role, &at, &generation)
		done.Arguments, done.At = json.RawMessage(arguments), time.UnixMilli(at).UTC()
		done.Generation = int(generation.Int64)

		return done, err //nolint:wrapcheck // collect says what failed
	})
}

func (w *worklist) Insert(ctx context.Context, item *deskwork.Item, place deskwork.Place) error {
	position, _, err := w.keyFor(ctx, item.Ref, place)
	if err != nil {
		return err
	}

	document, err := json.Marshal(item)
	if err != nil {
		return repoerrors.Errorf("write a work item: %w", err)
	}

	system, externalID := sourceColumns(item)

	if _, err := w.tx.ExecContext(ctx,
		`INSERT INTO items (desk, ref, id, phase, position, source_system, source_external_id, document)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		w.desk, item.Ref, item.ID, string(item.Phase), position, system, externalID, string(document)); err != nil {
		return repoerrors.Errorf("save a new work item: %w", err)
	}

	return nil
}

func (w *worklist) Save(ctx context.Context, item *deskwork.Item) error {
	document, err := json.Marshal(item)
	if err != nil {
		return repoerrors.Errorf("write a work item: %w", err)
	}

	system, externalID := sourceColumns(item)

	result, err := w.tx.ExecContext(ctx,
		`UPDATE items SET phase = ?1, source_system = ?2, source_external_id = ?3, document = ?4,
			position = CASE WHEN ?5 THEN position END,
			closed_order = CASE WHEN NOT ?5 THEN coalesce(closed_order,
				(SELECT coalesce(max(closed_order), 0) + 1 FROM items WHERE desk = ?6)) END
		WHERE desk = ?6 AND ref = ?7`,
		string(item.Phase), system, externalID, string(document), item.IsOpen(), w.desk, item.Ref)
	if err != nil {
		return repoerrors.Errorf("save a work item: %w", err)
	}

	saved, err := result.RowsAffected()
	if err != nil {
		return repoerrors.Errorf("save a work item: %w", err)
	}

	if saved != 1 {
		return repoerrors.Errorf("save %s: %d items changed, not 1", item.Ref, saved)
	}

	return nil
}

func sourceColumns(item *deskwork.Item) (system, externalID sql.NullString) {
	if item.Source == nil {
		return system, externalID
	}

	return sql.NullString{String: item.Source.System, Valid: true}, sql.NullString{String: item.Source.ExternalID, Valid: true}
}

func (w *worklist) Move(ctx context.Context, ref string, place deskwork.Place) (moved bool, err error) {
	position, there, err := w.keyFor(ctx, ref, place)
	if err != nil || there {
		return false, err
	}

	if _, err := w.tx.ExecContext(ctx,
		"UPDATE items SET position = ? WHERE desk = ? AND ref = ?", position, w.desk, ref); err != nil {
		return false, repoerrors.Errorf("move a work item: %w", err)
	}

	return true, nil
}

func (w *worklist) Record(ctx context.Context, done *deskwork.Operation) error {
	ref := sql.NullString{String: done.Ref, Valid: done.Ref != ""}
	generation := sql.NullInt64{Int64: int64(done.Generation), Valid: done.Ref != ""}

	if _, err := w.tx.ExecContext(ctx,
		`INSERT INTO operations (id, desk, ref, action, arguments, actor_name, actor_role, at, generation)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		done.ID, w.desk, ref, done.Action, string(done.Arguments), done.Actor.Name, string(done.Actor.Role),
		done.At.UnixMilli(), generation); err != nil {
		return repoerrors.Errorf("record what was done: %w", err)
	}

	return nil
}

// keyFor makes the order key that puts an item at a place, and says whether the
// item is there already.
func (w *worklist) keyFor(ctx context.Context, ref string, place deskwork.Place) (position string, there bool, err error) {
	var low, high string

	current, err := w.position(ctx, "SELECT position FROM items WHERE desk = ? AND ref = ?", ref)
	if err != nil {
		return "", false, err
	}

	anchor := ""

	if place.Anchor != "" {
		anchor, err = w.position(ctx, "SELECT position FROM items WHERE desk = ? AND ref = ?", place.Anchor)
		if err != nil {
			return "", false, err
		}

		if anchor == "" {
			return "", false, repoerrors.Errorf("%s has no position to stand next to", place.Anchor)
		}
	}

	// The item itself is no neighbor: it is the one that leaves its place.
	const (
		first = "SELECT min(position) FROM items WHERE desk = ? AND ref <> ?"
		last  = "SELECT max(position) FROM items WHERE desk = ? AND ref <> ?"
	)

	switch place.Position {
	case deskwork.PositionTop:
		high, err = w.position(ctx, first, ref)
	case deskwork.PositionBottom:
		low, err = w.position(ctx, last, ref)
	case deskwork.PositionBefore:
		high = anchor
		low, err = w.position(ctx, last+" AND position < ?", ref, anchor)
	case deskwork.PositionAfter:
		low = anchor
		high, err = w.position(ctx, first+" AND position > ?", ref, anchor)
	default:
		return "", false, repoerrors.Errorf("%q is not a place on a worklist", place.Position)
	}

	if err != nil {
		return "", false, err
	}

	if current > low && (high == "" || current < high) {
		return current, true, nil
	}

	return keyBetween(low, high), false, nil
}

// position reads one order key, or "" when there is none.
func (w *worklist) position(ctx context.Context, query string, arguments ...any) (string, error) {
	var position sql.NullString

	err := w.tx.QueryRowContext(ctx, query, append([]any{w.desk}, arguments...)...).Scan(&position)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", repoerrors.Errorf("read an item's position: %w", err)
	}

	return position.String, nil
}
