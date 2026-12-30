package deskwork

import (
	"context"
	"encoding/json"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
)

// connected is the action of the line of the log that names a list before its first
// claim. The line's ID is the list's, and its arguments are the desk's address.
const connected = "connect"

// Connect says which desk on Musher a worklist is to be kept for, and mints the
// list's ID the first time, so that a claim whose answer was lost is made again as
// the same list. Nothing may be sent before Settle has the answer to a claim.
//
// Until then the ID is a line of the log, which an older musher passes over. So a
// claim that Musher refuses leaves the file as it was for one, and the list free to
// be claimed at another desk.
func (s *Service) Connect(ctx context.Context, desk string, address Address) (*Copy, error) {
	if err := firstError(
		CheckDesk(desk),
		checkLine("Musher's address", address.API, maxLink, true),
		checkLine("The organization's id", address.Organization, maxName, true),
		checkLine("The desk's id", address.Desk, maxName, true),
	); err != nil {
		return nil, err
	}

	var known *Copy

	err := s.store.Write(ctx, desk, func(writer Writer) (err error) {
		known, err = writer.Copy(ctx)

		switch {
		case err != nil:
			return err //nolint:wrapcheck // the store says what failed
		case known != nil && known.Address != address:
			// What is known of one copy says nothing about another.
			return refuse(CodeConflict, "Use the desk it was first connected to",
				"The worklist of %s is connected to another desk on Musher", desk)
		case known != nil:
			return nil
		}

		if known, err = connection(ctx, writer, func(line *Copy) bool { return line.Address == address }); err != nil || known != nil {
			return err
		}

		id, err := s.mint.ID()
		if err != nil {
			return err
		}

		arguments, err := encode(address)
		if err != nil {
			return err
		}

		known = &Copy{Address: address, ListID: id}

		return writer.Record(ctx, &Operation{ID: id, Action: connected, Arguments: arguments, Actor: host, At: s.mint.Now().UTC()})
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	return known, nil
}

// Connection is the list as Connect named it for a desk on Musher, whether or not a
// claim was answered since. It is nil when Connect never did.
func (s *Service) Connection(ctx context.Context, desk string, address Address) (*Copy, error) {
	if err := CheckDesk(desk); err != nil {
		return nil, err
	}

	var known *Copy

	err := s.store.Read(ctx, desk, func(reader Reader) (err error) {
		if known, err = reader.Copy(ctx); err != nil || known != nil {
			return err //nolint:wrapcheck // the store says what failed
		}

		known, err = connection(ctx, reader, func(line *Copy) bool { return line.Address == address })

		return err
	})

	return known, err //nolint:wrapcheck // the store says what failed
}

// connection finds a list that Connect named in the log.
func connection(ctx context.Context, reader Reader, isWanted func(line *Copy) bool) (*Copy, error) {
	lines, err := reader.History(ctx, "")
	if err != nil {
		return nil, err //nolint:wrapcheck // the store says what failed
	}

	for i := range lines {
		if lines[i].Action != connected {
			continue
		}

		named := &Copy{ListID: lines[i].ID}
		if err := json.Unmarshal(lines[i].Arguments, &named.Address); err != nil {
			return nil, repoerrors.Errorf("read a line of the log: %w", err)
		}

		if isWanted(named) {
			return named, nil
		}
	}

	return nil, nil //nolint:nilnil // most lists were never connected, and that is no failure
}
