package desksetup

import (
	"slices"
	"strconv"

	"github.com/musher-dev/musher-cli/internal/cli/kit"
	"github.com/musher-dev/musher-cli/internal/client"
	"github.com/musher-dev/musher-cli/internal/document"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/wording"
)

// successCriteria is the one part of a charter that is a list.
const successCriteria = "successCriteria"

// readCharter reads the parts of a charter that a file has. How long they may be is
// Musher's to check.
func readCharter(file string) (func(*client.DeskCharter), error) {
	read, err := readFile(file)
	if err != nil {
		return nil, err
	}

	parts, isObject := read.Value().(map[string]any)
	if !isObject || len(parts) == 0 {
		return nil, wrongFile(file, read, "", "it has no parts of a charter, such as mission")
	}

	var written client.DeskCharter

	texts := textsOf(&written)

	for name, value := range parts {
		if name == successCriteria {
			lines, isList := linesOf(value)
			if !isList {
				return nil, wrongFile(file, read, "/"+name, "it has to be a list of lines, or []")
			}

			written.SuccessCriteria = lines

			continue
		}

		into, known := texts[name]
		if !known {
			return nil, wrongFile(file, read, "/"+name, "a charter has no such part")
		}

		text, isText := value.(string)
		if !isText {
			return nil, wrongFile(file, read, "/"+name, `it has to be text, or ""`)
		}

		*into = text
	}

	return func(charter *client.DeskCharter) {
		now := textsOf(charter)

		for name := range parts {
			if name == successCriteria {
				charter.SuccessCriteria = written.SuccessCriteria
			} else {
				*now[name] = *texts[name]
			}
		}
	}, nil
}

// textsOf are the parts of a charter that are text, by the name the API gives them.
func textsOf(charter *client.DeskCharter) map[string]*string {
	return map[string]*string{
		"mission": &charter.Mission, "owns": &charter.Owns, "doesNotOwn": &charter.DoesNotOwn,
		"priorities": &charter.Priorities, "never": &charter.Never, "stopsAndAsks": &charter.StopsAndAsks,
	}
}

func linesOf(value any) ([]string, bool) {
	items, isList := value.([]any)
	lines := make([]string, 0, len(items))

	for _, item := range items {
		line, isText := item.(string)
		if !isText {
			return nil, false
		}

		lines = append(lines, line)
	}

	return lines, isList
}

// readChannels reads all the channels of a desk.
func readChannels(file string) (*[]client.DeskChannel, error) {
	read, err := readFile(file)
	if err != nil {
		return nil, err
	}

	items, isList := read.Value().([]any)
	if !isList {
		return nil, wrongFile(file, read, "", "it has to be a list of channels, or []")
	}

	channels := make([]client.DeskChannel, len(items))

	for index, item := range items {
		channel := &channels[index]
		fields := map[string]*string{"system": &channel.System, "name": &channel.Name, "link": &channel.Link, "usedFor": &channel.UsedFor}
		pointer := "/" + strconv.Itoa(index)

		given, isObject := item.(map[string]any)
		if !isObject {
			return nil, wrongFile(file, read, pointer, "a channel has system, name, link and usedFor")
		}

		for name, value := range given {
			text, isText := value.(string)
			if fields[name] == nil || !isText {
				return nil, wrongFile(file, read, pointer+"/"+name, "a channel has system, name, link and usedFor, each of them text")
			}

			*fields[name] = text
		}

		if slices.Contains([]string{channel.System, channel.Name, channel.Link, channel.UsedFor}, "") {
			return nil, wrongFile(file, read, pointer, "a channel needs all of system, name, link and usedFor")
		}
	}

	return &channels, nil
}

func readFile(file string) (*document.Document, error) {
	text, err := kit.ReadValue(file)
	if err != nil {
		return nil, err
	}

	read, found := document.Parse(file, []byte(text))
	if read != nil {
		return read, nil
	}

	place := wording.Printable(file)
	if len(found) > 0 && found[0].Line > 0 {
		place += ":" + strconv.Itoa(found[0].Line)
	}

	return nil, clierrors.New(clierrors.ExitInvalidSpec, "Could not read "+place+" as YAML or JSON, so nothing was changed")
}

// wrongFile says what is wrong in a file, and where.
func wrongFile(file string, read *document.Document, pointer, why string) error {
	place := wording.Printable(file)
	if pointer != "" {
		place += ":" + strconv.Itoa(read.Position(pointer).Line) + " " + wording.Printable(pointer)
	}

	return clierrors.New(clierrors.ExitInvalidSpec, "Nothing was changed. "+place+": "+why).
		WithHint("See 'musher desk update --help' for what goes into the file")
}
