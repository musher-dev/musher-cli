// Package prompt provides interactive prompts for the Musher CLI.
package prompt

import (
	"bufio"
	"errors"
	"io"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"

	"github.com/muesli/cancelreader"
	repoerrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/output"
	"golang.org/x/term"
)

// Prompter handles interactive prompts.
type Prompter struct {
	out    *output.Writer
	reader *bufio.Reader
}

// New creates a new Prompter. It asks on stdout, or on stderr with --json, when
// stdout has only the answer.
func New(out *output.Writer) *Prompter {
	if out.JSON {
		out = out.ForPerson()
	}

	return &Prompter{
		out:    out,
		reader: bufio.NewReader(os.Stdin),
	}
}

// CanPrompt returns true if interactive prompts are available.
func (p *Prompter) CanPrompt() bool {
	return term.IsTerminal(int(os.Stdin.Fd())) && !p.out.NoInput
}

// Confirm prompts for a yes/no confirmation.
func (p *Prompter) Confirm(message string, defaultValue bool) (bool, error) {
	defaultStr := "y/N"
	if defaultValue {
		defaultStr = "Y/n"
	}

	p.out.Print("%s [%s]: ", message, defaultStr)

	input, err := p.reader.ReadString('\n')
	if err != nil {
		return defaultValue, repoerrors.Errorf("failed to read input: %w", err)
	}

	input = strings.TrimSpace(strings.ToLower(input))
	if input == "" {
		return defaultValue, nil
	}

	return input == "y" || input == "yes", nil
}

// Input prompts for one line of text. An empty answer returns defaultValue.
func (p *Prompter) Input(message, defaultValue string) (string, error) {
	if defaultValue != "" {
		p.out.Print("%s [%s]: ", message, defaultValue)
	} else {
		p.out.Print("%s: ", message)
	}

	input, err := p.reader.ReadString('\n')
	if err != nil {
		return defaultValue, repoerrors.Errorf("failed to read input: %w", err)
	}

	if input = strings.TrimSpace(input); input == "" {
		return defaultValue, nil
	}

	return input, nil
}

// Line reads one line without asking for it, for a value that is piped in.
func (p *Prompter) Line() (string, error) {
	line, err := p.reader.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", repoerrors.Errorf("failed to read input: %w", err)
	}

	return strings.TrimSpace(line), nil
}

// stoppable is standard input as the canceler should see it. On Windows it
// would take the console out of line mode, with no echo and no Ctrl+C, so there
// it gets a reader it cannot stop: the next line typed may be lost.
func stoppable(system string) io.Reader {
	if system == "windows" {
		return struct{ io.Reader }{os.Stdin}
	}

	return os.Stdin
}

// Lines delivers each line typed from now on, and closes when there are no
// more. Call stop when done: until then, whatever reads the terminal next would
// lose what is typed to this.
func (p *Prompter) Lines() (lines <-chan string, stop func()) {
	typed := make(chan string)
	stopped := make(chan struct{})

	source, err := cancelreader.NewReader(stoppable(runtime.GOOS))
	if err != nil {
		close(typed)

		return typed, func() {}
	}

	go func() {
		defer close(typed)

		reader := bufio.NewReader(source)

		for {
			line, readErr := reader.ReadString('\n')
			if line = strings.TrimSpace(line); line != "" {
				select {
				case typed <- line:
				case <-stopped:
					return
				}
			}

			if readErr != nil {
				return
			}
		}
	}()

	return typed, sync.OnceFunc(func() {
		close(stopped)

		if source.Cancel() {
			// Wait until nothing reads the terminal.
			for range typed {
			}
		}

		_ = source.Close() // the canceler, not the terminal
	})
}

// Password prompts for a password, showing * for each character typed.
func (p *Prompter) Password(prompt string) (string, error) {
	p.out.Print("%s: ", prompt)

	stdinFd := int(os.Stdin.Fd())

	oldState, err := term.MakeRaw(stdinFd)
	if err != nil {
		return "", repoerrors.Errorf("failed to set raw mode: %w", err)
	}

	defer func() { _ = term.Restore(stdinFd, oldState) }() //nolint:errcheck // best-effort terminal restore

	var (
		buf []byte
		key [1]byte
	)

	for {
		_, err := os.Stdin.Read(key[:])
		if err != nil {
			p.out.Println()
			return "", repoerrors.Errorf("failed to read input: %w", err)
		}

		switch {
		case key[0] == '\r' || key[0] == '\n':
			_ = term.Restore(stdinFd, oldState) //nolint:errcheck // best-effort terminal restore

			p.out.Println()

			return string(buf), nil
		case key[0] == 0x03: // Ctrl+C
			_ = term.Restore(stdinFd, oldState) //nolint:errcheck // best-effort terminal restore

			p.out.Println()

			proc, _ := os.FindProcess(os.Getpid()) //nolint:errcheck // best-effort signal delivery
			_ = proc.Signal(os.Interrupt)          //nolint:errcheck // best-effort signal delivery

			return "", errors.New("interrupted")
		case key[0] == 127 || key[0] == 0x08: // Backspace / Delete
			if len(buf) > 0 {
				buf = buf[:len(buf)-1]

				p.out.Print("\b \b")
			}
		case key[0] >= 32: // Printable character
			buf = append(buf, key[0])

			p.out.Print("*")
		}
	}
}

// Select prompts the user to select from a list of options.
func (p *Prompter) Select(message string, options []string) (int, error) {
	p.out.Println(message)

	for i, opt := range options {
		p.out.Print("  [%d] %s\n", i+1, opt)
	}

	p.out.Println()

	for {
		p.out.Print("Select [1-%d]: ", len(options))

		input, err := p.reader.ReadString('\n')
		if err != nil {
			return -1, repoerrors.Errorf("failed to read input: %w", err)
		}

		input = strings.TrimSpace(input)
		if input == "" {
			continue
		}

		num, err := strconv.Atoi(input)
		if err != nil || num < 1 || num > len(options) {
			p.out.Warning("Invalid selection. Please enter a number between 1 and %d", len(options))
			continue
		}

		return num - 1, nil
	}
}

// SelectMultiple prompts the user to select one or more items from a list.
// Accepts comma-separated numbers (e.g. "1,3,5") or "all".
// Returns selected indices (0-based).
func (p *Prompter) SelectMultiple(message string, options []string) ([]int, error) {
	p.out.Println(message)

	for i, opt := range options {
		p.out.Print("  [%d] %s\n", i+1, opt)
	}

	p.out.Println()

	for {
		p.out.Print("Select [1-%d, comma-separated, or \"all\"]: ", len(options))

		input, err := p.reader.ReadString('\n')
		if err != nil {
			return nil, repoerrors.Errorf("failed to read input: %w", err)
		}

		input = strings.TrimSpace(input)
		if input == "" {
			continue
		}

		if strings.EqualFold(input, "all") {
			return allIndices(len(options)), nil
		}

		indices, valid := parseSelections(input, len(options), p.out)
		if !valid || len(indices) == 0 {
			continue
		}

		return indices, nil
	}
}

func allIndices(n int) []int {
	indices := make([]int, n)
	for i := range indices {
		indices[i] = i
	}

	return indices
}

func parseSelections(input string, optionCount int, out *output.Writer) ([]int, bool) {
	parts := strings.Split(input, ",")
	seen := make(map[int]bool)

	var indices []int

	for _, part := range parts {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}

		num, err := strconv.Atoi(part)
		if err != nil || num < 1 || num > optionCount {
			out.Warning("Invalid selection %q. Please enter numbers between 1 and %d", part, optionCount)
			return nil, false
		}

		idx := num - 1
		if !seen[idx] {
			seen[idx] = true
			indices = append(indices, idx)
		}
	}

	return indices, true
}

// APIKey prompts for an API key with masked input (asterisks).
func (p *Prompter) APIKey() (string, error) {
	return p.Password("Enter your API key")
}
