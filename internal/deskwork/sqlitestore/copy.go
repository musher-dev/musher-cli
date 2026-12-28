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

// Copy is the one place that asks for the file's version: whoever finds no copy
// has nothing else to read about one.
func (w *worklist) Copy(ctx context.Context) (*deskwork.Copy, error) {
	if w.version <= unconnected {
		return nil, nil //nolint:nilnil // as with no row, below
	}

	var (
		known                            deskwork.Copy
		writer, first, applied, syncedAt sql.NullInt64
		operation, cursor                sql.NullString
	)

	err := w.tx.QueryRowContext(ctx,
		`SELECT api_url, organization_id, desk_id, list_id, writer_number, first_seq, applied_seq, applied_operation_id,
			changes_cursor, synced_at
		FROM copies WHERE desk = ?`, w.desk).
		Scan(&known.API, &known.Organization, &known.Desk, &known.ListID, &writer, &first, &applied, &operation, &cursor, &syncedAt)

	switch {
	case errors.Is(err, sql.ErrNoRows):
		return nil, nil //nolint:nilnil // most worklists have no copy, and that is no failure
	case err != nil:
		return nil, repoerrors.Errorf("read what is known of the copy: %w", err)
	}

	known.Writer, known.First, known.Cursor = int(writer.Int64), first.Int64, cursor.String

	if applied.Valid {
		known.Applied = &deskwork.Mark{Sequence: applied.Int64, OperationID: operation.String}
	}

	if syncedAt.Valid {
		known.SyncedAt = time.UnixMilli(syncedAt.Int64).UTC()
	}

	return &known, nil
}

// SaveCopy also raises the file to the version that can hold a copy, in the
// transaction that writes the first.
func (w *worklist) SaveCopy(ctx context.Context, known *deskwork.Copy) error {
	if err := raise(ctx, w.tx, w.version, len(migrations)); err != nil {
		return err
	}

	w.version = len(migrations)

	var applied deskwork.Mark
	if known.Applied != nil {
		applied = *known.Applied
	}

	if _, err := w.tx.ExecContext(ctx,
		`INSERT OR REPLACE INTO copies (desk, api_url, organization_id, desk_id, list_id, writer_number, first_seq,
			applied_seq, applied_operation_id, changes_cursor, synced_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		w.desk, known.API, known.Organization, known.Desk, known.ListID,
		sql.NullInt64{Int64: int64(known.Writer), Valid: known.Writer != 0},
		sql.NullInt64{Int64: known.First, Valid: known.Writer != 0},
		sql.NullInt64{Int64: applied.Sequence, Valid: known.Applied != nil},
		optional(applied.OperationID), optional(known.Cursor),
		sql.NullInt64{Int64: known.SyncedAt.UnixMilli(), Valid: !known.SyncedAt.IsZero()}); err != nil {
		return repoerrors.Errorf("save what is known of the copy: %w", err)
	}

	return nil
}

// optional is NULL for a text that is empty.
func optional(text string) sql.NullString { return sql.NullString{String: text, Valid: text != ""} }

func (w *worklist) ItemCopies(ctx context.Context) ([]deskwork.ItemCopy, error) {
	rows, err := w.tx.QueryContext(ctx,
		`SELECT items.id, items.ref, generation, closed_seq, musher_id, musher_ref, stays_here,
			not_applied_reason, not_applied_detail, not_applied_version, not_applied_seq
		FROM item_copies JOIN items ON items.id = item_id WHERE items.desk = ? ORDER BY items.id`, w.desk)
	if err != nil {
		return nil, repoerrors.Errorf("read what is known of the copy's items: %w", err)
	}

	return collect(rows, func(rows *sql.Rows) (known deskwork.ItemCopy, err error) {
		var (
			generation, closed, sequence             sql.NullInt64
			musherID, musherRef, why, detail, theirs sql.NullString
		)

		if err := rows.Scan(&known.ID, &known.Ref, &generation, &closed, &musherID, &musherRef, &known.StaysHere,
			&why, &detail, &theirs, &sequence); err != nil {
			return known, err //nolint:wrapcheck // collect says what failed
		}

		known.Generation, known.MusherID, known.MusherRef = int(generation.Int64), musherID.String, musherRef.String

		if closed.Valid {
			known.ClosedAfter = &closed.Int64
		}

		if !why.Valid {
			return known, nil
		}

		known.NotApplied = &deskwork.NotApplied{
			Reason: deskwork.Reason(why.String), Detail: detail.String, Sequence: sequence.Int64,
		}

		if theirs.Valid {
			item, err := decode(theirs.String)
			known.NotApplied.Musher = &item

			return known, err
		}

		return known, nil
	})
}

func (w *worklist) SaveItemCopy(ctx context.Context, known *deskwork.ItemCopy) error {
	var (
		mark   deskwork.NotApplied
		theirs sql.NullString
	)

	if known.NotApplied != nil {
		mark = *known.NotApplied
	}

	if mark.Musher != nil {
		document, err := json.Marshal(mark.Musher)
		if err != nil {
			return repoerrors.Errorf("write a work item: %w", err)
		}

		theirs = optional(string(document))
	}

	if _, err := w.tx.ExecContext(ctx,
		`INSERT OR REPLACE INTO item_copies (item_id, generation, closed_seq, musher_id, musher_ref, stays_here,
			not_applied_reason, not_applied_detail, not_applied_version, not_applied_seq)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		known.ID, sql.NullInt64{Int64: int64(known.Generation), Valid: known.Generation != 0}, known.ClosedAfter,
		optional(known.MusherID), optional(known.MusherRef), known.StaysHere,
		optional(string(mark.Reason)), optional(mark.Detail), theirs,
		sql.NullInt64{Int64: mark.Sequence, Valid: known.NotApplied != nil}); err != nil {
		return repoerrors.Errorf("save what is known of the copy's item: %w", err)
	}

	return nil
}

func (w *worklist) KeepClosedHere(ctx context.Context) error {
	if _, err := w.tx.ExecContext(ctx,
		`INSERT INTO item_copies (item_id, stays_here) SELECT id, 1 FROM items WHERE desk = ? AND closed_order IS NOT NULL
		ON CONFLICT (item_id) DO UPDATE SET stays_here = 1`, w.desk); err != nil {
		return repoerrors.Errorf("keep the closed work here: %w", err)
	}

	return nil
}

func (w *worklist) ItemByID(ctx context.Context, id string) (item *deskwork.Item, found bool, err error) {
	return decodeRow(w.tx.QueryRowContext(ctx, "SELECT document FROM items WHERE desk = ? AND id = ?", w.desk, id))
}

func (w *worklist) Unsent(ctx context.Context, after int64) ([]deskwork.Line, error) {
	rows, err := w.tx.QueryContext(ctx,
		`SELECT line.seq, items.id, line.id, line.ref, line.action, line.arguments, line.actor_name, line.actor_role,
			line.at, line.generation
		FROM operations AS line
		LEFT JOIN items ON items.desk = line.desk AND items.ref = line.ref
		LEFT JOIN item_copies ON item_copies.item_id = items.id
		LEFT JOIN copies ON copies.desk = line.desk
		WHERE line.desk = ?1 AND line.seq > ?2 AND line.actor_role <> ?3
			AND (line.seq > coalesce(copies.first_seq, 0) OR items.id IS NOT NULL AND NOT coalesce(item_copies.stays_here, 0))
			AND NOT EXISTS (SELECT 1 FROM operations AS later WHERE later.desk = line.desk AND later.ref = line.ref
				AND later.seq > line.seq AND later.actor_role = ?3)
		ORDER BY line.seq`, w.desk, after, string(deskwork.RoleHost))
	if err != nil {
		return nil, repoerrors.Errorf("read what was not sent: %w", err)
	}

	return collect(rows, func(rows *sql.Rows) (line deskwork.Line, err error) {
		var (
			itemID, ref sql.NullString
			arguments   string
			doneAt      int64
			generation  sql.NullInt64
		)

		err = rows.Scan(&line.Sequence, &itemID, &line.ID, &ref, &line.Action, &arguments, &line.Actor.Name,
			&line.Actor.Role, &doneAt, &generation)
		line.ItemID, line.Ref, line.Arguments = itemID.String, ref.String, json.RawMessage(arguments)
		line.At, line.Generation = time.UnixMilli(doneAt).UTC(), int(generation.Int64)

		return line, err //nolint:wrapcheck // collect says what failed
	})
}

func (w *worklist) HasLine(ctx context.Context, line deskwork.Mark) (has bool, err error) {
	if err = w.tx.QueryRowContext(ctx, "SELECT EXISTS (SELECT 1 FROM operations WHERE desk = ? AND seq = ? AND id = ?)",
		w.desk, line.Sequence, line.OperationID).Scan(&has); err != nil {
		return false, repoerrors.Errorf("look for a line of the log: %w", err)
	}

	return has, nil
}

func (w *worklist) LastLine(ctx context.Context) (sequence int64, err error) {
	if err = w.tx.QueryRowContext(ctx,
		"SELECT coalesce(max(seq), 0) FROM operations WHERE desk = ?", w.desk).Scan(&sequence); err != nil {
		return 0, repoerrors.Errorf("look for the end of the log: %w", err)
	}

	return sequence, nil
}

func (w *worklist) SortClosed(ctx context.Context, ref string) error {
	const closedAt = "unixepoch(json_extract(document, '$.closedAt'), 'subsec')"

	// The place of the first that closed later. With none, Save's place is right.
	var place sql.NullInt64

	if err := w.tx.QueryRowContext(ctx,
		`SELECT min(closed_order) FROM items WHERE desk = ?1 AND ref <> ?2 AND closed_order IS NOT NULL
			AND `+closedAt+` > (SELECT `+closedAt+` FROM items WHERE desk = ?1 AND ref = ?2)`,
		w.desk, ref).Scan(&place); err != nil {
		return repoerrors.Errorf("place a closed work item: %w", err)
	}

	if !place.Valid {
		return nil
	}

	if _, err := w.tx.ExecContext(ctx,
		`UPDATE items SET closed_order = CASE WHEN ref = ?2 THEN ?3 ELSE closed_order + 1 END
		WHERE desk = ?1 AND (ref = ?2 OR closed_order >= ?3)`, w.desk, ref, place.Int64); err != nil {
		return repoerrors.Errorf("place a closed work item: %w", err)
	}

	return nil
}
