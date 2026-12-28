//go:build slim

package main

import (
	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/cli"
)

const edition = buildinfo.Slim

func newProgram() *cli.Program { return newSlimProgram() }
