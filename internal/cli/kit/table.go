package kit

import (
	"context"
	"fmt"
	"strings"
	"text/tabwriter"

	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// renderList writes a list for a person.
func renderList[T any](ctx context.Context, out *output.Writer, spec *ListSpec[T], page *client.Page[T]) error {
	if spec.Text != nil {
		if written, err := spec.Text(ctx, out); written || err != nil {
			return err
		}
	}

	renderTable(out, spec, page)

	if spec.After != nil {
		spec.After(out)
	}

	return nil
}

// renderTable writes the table to stdout, and says on stderr when it is not the
// whole list. With --json, meta says so.
func renderTable[T any](out *output.Writer, spec *ListSpec[T], page *client.Page[T]) {
	if len(page.Data) == 0 && !page.Meta.HasMore {
		out.Muted("%s", spec.Empty)

		return
	}

	writer := tabwriter.NewWriter(out.Out, 0, 0, 2, ' ', 0)
	cells := make([]string, len(spec.Columns))

	for index := range spec.Columns {
		cells[index] = spec.Columns[index].Title
	}

	fmt.Fprintln(writer, strings.Join(cells, "\t"))

	for row := range page.Data {
		for index := range spec.Columns {
			cells[index] = wording.OrDash(spec.Columns[index].Value(&page.Data[row]))
		}

		fmt.Fprintln(writer, strings.Join(cells, "\t"))
	}

	_ = writer.Flush() //nolint:errcheck // a failed stdout flush is reported by the shell, not by us

	SayMore(out, len(page.Data), spec.Things, page.Meta)
}

// SayMore tells a person how to see the rest of a list that was cut short.
func SayMore(out *output.Writer, shown int, things string, meta client.PageMeta) {
	if !meta.HasMore {
		return
	}

	// What was left out of the middle of a list has no cursor that leads there.
	goOn := ""
	if meta.NextCursor != "" {
		goOn = ", or go on with --cursor " + meta.NextCursor
	}

	out.Info("These are the first %d %s, and there are more. List them all with --all%s", shown, things, goOn)
}
