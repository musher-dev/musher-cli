package agenthealth

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"time"

	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/healthreport"
	"github.com/musher-dev/musher-cli/internal/observability"
	"github.com/musher-dev/musher-cli/internal/safeio"
)

// mostCharterNote is the largest note that is read.
const mostCharterNote = 1 << 10

var (
	charterStates  = []string{healthreport.CharterTold, healthreport.CharterNotTold, healthreport.CharterUnknown}
	charterReasons = []string{healthreport.CharterNoSpec, healthreport.CharterSettingsOff, healthreport.CharterTooLong}
)

// KeepCharterNote leaves for another reporter of this user whether the harness that
// now starts was told the agent's charter, and answers what takes the note away. reason is ""
// but for a charter that it was not told. The note has no word of the charter. Trouble
// with it goes to the log: no agent is kept from starting for it.
func KeepCharterNote(ctx context.Context, file, state, reason string) (forget func()) {
	log := observability.FromContext(ctx).With(slog.String("component", "agent-charter"))
	forget = func() {
		if err := os.Remove(file); err != nil && !errors.Is(err, os.ErrNotExist) {
			log.WarnContext(ctx, "could not remove the note about the charter", slog.Any("error", err))
		}
	}

	if err := noteCharter(file, state, reason, time.Now()); err != nil {
		log.WarnContext(ctx, "could not note whether the agent was told its charter", slog.Any("error", err))
		// What an earlier run left would be about another start.
		forget()
	}

	return forget
}

func noteCharter(file, state, reason string, startedAt time.Time) error {
	note := healthreport.AgentCharter{State: state, ReadAt: wireTime(startedAt)}
	if reason != "" {
		note.Reason = &reason
	}

	written, err := json.Marshal(note)
	if err != nil {
		return repoerrors.Errorf("write the note about the charter: %w", err)
	}

	if err := safeio.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err //nolint:wrapcheck // it says what failed
	}

	return safeio.WriteFileAtomic(file, append(written, '\n'), 0o600) //nolint:wrapcheck // it says what failed
}

// readCharter reads the note, or answers nil when there is none that can be used. What
// another program wrote is never passed on unless it is a word that is known.
func readCharter(file string) *healthreport.AgentCharter {
	if file == "" {
		return nil
	}

	// Looked at before it is opened: opening a pipe would wait for a writer.
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > mostCharterNote || !isOwn(info) {
		return nil
	}

	data, err := safeio.ReadFile(file)
	if err != nil {
		return nil
	}

	var note healthreport.AgentCharter
	if json.Unmarshal(data, &note) != nil || !slices.Contains(charterStates, note.State) {
		return nil
	}

	note.ReadAt = wireTime(note.ReadAt.Time)
	if note.ReadAt.IsZero() {
		return nil
	}

	if note.Reason != nil && (note.State != healthreport.CharterNotTold || !slices.Contains(charterReasons, *note.Reason)) {
		note.Reason = nil
	}

	return &note
}
