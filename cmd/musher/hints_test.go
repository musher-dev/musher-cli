package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"
)

var (
	namedFlag    = regexp.MustCompile("(?:^|[ '`(])--([a-z][a-z-]+)")
	namedCommand = regexp.MustCompile(`'musher ([a-z][a-z -]*)`)
)

// TestMessagesNameWhatExists reads every string the commands and use cases can
// show and checks the flags and commands it tells somebody to type.
func TestMessagesNameWhatExists(t *testing.T) {
	t.Parallel()

	root := newRootCmd()
	flags := map[string]bool{"help": true}
	collectFlags(root, flags)

	var files []string

	// "." with what is below it, so that a command that moves is still read.
	for _, dir := range []string{
		".", "../../internal/cli", "../../internal/session",
		"../../internal/platform", "../../internal/workflow", "../../internal/doctor",
	} {
		before := len(files)

		err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
			if err == nil && !entry.IsDir() && strings.HasSuffix(path, ".go") {
				files = append(files, path)
			}

			return err
		})
		if err != nil {
			t.Fatal(err)
		}

		if len(files) == before {
			t.Fatalf("%s has no Go file, so nothing would be checked", dir)
		}
	}

	for _, file := range files {
		// Runner mode is typed by no one.
		if strings.HasSuffix(file, "_test.go") || strings.HasPrefix(filepath.Base(file), "runner") {
			continue
		}

		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
		if err != nil {
			t.Fatal(err)
		}

		ast.Inspect(parsed, func(node ast.Node) bool {
			literal, ok := node.(*ast.BasicLit)
			if !ok || literal.Kind != token.STRING {
				return true
			}

			text, err := strconv.Unquote(literal.Value)
			if err != nil {
				t.Errorf("%s: %v", file, err)

				return true
			}

			text = strings.ReplaceAll(text, "$(brew --prefix)", "") // another program's flag

			for _, match := range namedFlag.FindAllStringSubmatch(text, -1) {
				if !flags[match[1]] {
					t.Errorf("%s: %q names --%s, which no command has", file, text, match[1])
				}
			}

			for _, match := range namedCommand.FindAllStringSubmatch(text, -1) {
				if words := strings.Fields(match[1]); !commandExists(root, words) {
					t.Errorf("%s: %q names 'musher %s', which does not exist", file, text, strings.Join(words, " "))
				}
			}

			return true
		})
	}
}

func collectFlags(cmd *cobra.Command, into map[string]bool) {
	add := func(flag *pflag.Flag) { into[flag.Name] = true }
	cmd.Flags().VisitAll(add)
	cmd.PersistentFlags().VisitAll(add)

	for _, child := range cmd.Commands() {
		collectFlags(child, into)
	}
}

// commandExists walks the words down the tree, up to an argument or a flag.
func commandExists(cmd *cobra.Command, words []string) bool {
	for _, word := range words {
		if !cmd.HasSubCommands() || strings.HasPrefix(word, "-") {
			return true
		}

		index := -1

		for position, child := range cmd.Commands() {
			if child.Name() == word {
				index = position
			}
		}

		if index < 0 {
			return false
		}

		cmd = cmd.Commands()[index]
	}

	return true
}
