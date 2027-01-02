// Package hostedagent makes the commands that run beside an agent hosted on Musher.
//
// Like runner mode, they have an API and a credential of their own. They never reach the
// public API or what a person is signed in with, so they are not made with cli/kit.
package hostedagent

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/musher-dev/musher-cli/internal/buildinfo"
	"github.com/musher-dev/musher-cli/internal/chatbridge"
	"github.com/musher-dev/musher-cli/internal/chatbridge/hermes"
	"github.com/musher-dev/musher-cli/internal/chatbridge/openclaw"
	"github.com/musher-dev/musher-cli/internal/chatbridge/opencode"
	"github.com/musher-dev/musher-cli/internal/chatbridge/relay"
	"github.com/musher-dev/musher-cli/internal/chatbridge/wire"
	"github.com/musher-dev/musher-cli/internal/cli/meta"
	"github.com/musher-dev/musher-cli/internal/env"
	clierrors "github.com/musher-dev/musher-cli/internal/errors"
	"github.com/musher-dev/musher-cli/internal/harness"
	"github.com/musher-dev/musher-cli/internal/output"
	"github.com/musher-dev/musher-cli/internal/safeio"
	"github.com/musher-dev/musher-cli/internal/service"
)

// New makes `musher hosted-agent`, which the image of an agent that Musher runs starts. People
// manage that agent with `musher agent`, as any other.
func New() *cobra.Command {
	bridge := newGroup("chat-bridge", "Let members chat with the agent",
		`Let members of the organization chat with the agent, through a bridge that runs
beside it.`, newChatBridgeRunCmd())

	bridge = meta.WithLifecycle(bridge, meta.Lifecycle{NoConfig: true, NoUpdates: true})

	cmd := newGroup("hosted-agent", "Run beside an agent that Musher hosts",
		`Run what an agent that Musher hosts needs beside it, in its container.

These commands are not for people: the agent's own image starts them. They use a
key of their own, and never your sign-in. 'musher agent' has what people do with an
agent.`, bridge)

	return meta.ForMachines(meta.NeedsOffering(cmd, meta.OfferingHosting))
}

func newGroup(use, short, long string, children ...*cobra.Command) *cobra.Command {
	cmd := &cobra.Command{
		Use: use, Short: short, Long: long, Args: meta.GroupArgs,
		RunE: func(cmd *cobra.Command, _ []string) error { return cmd.Help() },
	}
	cmd.AddCommand(children...)

	return cmd
}

// bridgeFlags holds the parsed command line of `chat-bridge run`.
type bridgeFlags struct {
	harness string
	keyFile string
}

func newChatBridgeRunCmd() *cobra.Command {
	flags := &bridgeFlags{}

	cmd := &cobra.Command{
		Use:   "run",
		Short: "Pass chat messages between Musher and the agent, until stopped",
		Long: `Pass chat messages between Musher and the agent in this container, until stopped
with SIGTERM or Ctrl-C.

The bridge opens no port. It connects to Musher's relay, takes the commands of the
members who chat, gives them to the agent's harness on this machine, and sends back
what the agent does. When either cannot be reached, it goes on trying.

It reads its settings from the environment:
  MUSHER_CHAT_RELAY_URL  the address of the relay
  MUSHER_CHAT_KEY_FILE   a file that holds the key, like --key-file
  MUSHER_CHAT_KEY        the key itself, when no file is named

It also tells Musher about once a minute how a Hermes or an OpenClaw is: its version,
whether it answers, whether it was told its charter, and how much of the computer is
in use. It sends nothing that anybody wrote. Chat goes on when a report fails.

For --harness hermes:
  HERMES_HOME            where Hermes keeps its files

Hermes tells the agent in a chat only what each message brings. So when 'musher agent run'
started Hermes, the bridge sends the agent's charter with every message. When it can no
longer read the charter, it refuses the message.

For --harness openclaw:
  OPENCLAW_STATE_DIR         where OpenClaw keeps its files
  OPENCLAW_GATEWAY_PASSWORD  the password of OpenClaw's gateway

For --harness opencode:
  OPENCODE_PASSWORD      the password of OpenCode's server, which has to be version 2

Without an address or a key, chat is off: the bridge says nothing and exits with 0.
It also exits with 0 when Musher says that chat is off for the agent. It exits with 4
when a setting is wrong. Starting it again does not help then.

On Linux it hides its key from other programs of the same user. It cannot hide a
key that they can read elsewhere, such as in the file, or in the environment of
what started the bridge.`,
		Example: `  musher hosted-agent chat-bridge run --harness hermes --key-file /run/secrets/chat-key
  musher hosted-agent chat-bridge run --harness openclaw --key-file /run/secrets/chat-key
  musher hosted-agent chat-bridge run --harness opencode --key-file /run/secrets/chat-key`,
		Args:        meta.NoArgs,
		Annotations: meta.Calls(),
		RunE:        func(cmd *cobra.Command, _ []string) error { return runChatBridge(cmd, flags) },
	}

	set := cmd.Flags()
	set.StringVar(&flags.harness, "harness", "", "What runs the agent: hermes, openclaw or opencode (required)")
	set.StringVar(&flags.keyFile, "key-file", "", "File that holds the key of the relay (default: MUSHER_CHAT_KEY_FILE)")

	return meta.WithLifecycle(cmd, meta.Lifecycle{Service: true, NoConfig: true, NoUpdates: true})
}

func runChatBridge(cmd *cobra.Command, flags *bridgeFlags) error {
	out := output.FromContext(cmd.Context())

	// The agent runs as the same user, and could read the key. So this is first.
	if err := service.Hide(); err != nil {
		out.Warning("The key of the relay cannot be hidden from other programs: %v", err)
	}

	settings, err := flags.settings()
	if err != nil || settings == nil {
		return err
	}

	ctx, stop := service.Context(cmd.Context())
	defer stop()

	say := func(line string) { out.Info("%s %s", time.Now().UTC().Format(time.RFC3339), line) }

	link := relay.New(&relay.Options{
		Base: settings.base, Key: settings.key, Harness: settings.harness, Version: buildinfo.Version, Say: say,
	})

	driver := settings.driver(link.Emit, say)
	runBeside(ctx, link, driver, settings.harness, say)

	return nil
}

// runBeside passes on chat until ctx ends, and reports how the agent is meanwhile.
func runBeside(ctx context.Context, link *relay.Relay, driver chatbridge.Driver, name string, say func(line string)) {
	reporting, stopReporting := context.WithCancel(ctx)

	var reports sync.WaitGroup

	reports.Go(func() { reportHealth(reporting, link, driver, name, say) })

	chatbridge.Run(ctx, link, driver)
	stopReporting()
	reports.Wait()
}

// settings are what the bridge needs to run.
type settings struct {
	base, key string
	// harness is its name, and home the folder in which it keeps its files.
	harness, home string
	// password is that of OpenClaw's gateway, or of OpenCode's server.
	password string
}

func (s *settings) driver(emit func(event wire.Event), say func(line string)) chatbridge.Driver {
	switch s.harness {
	case openclaw.Name:
		return openclaw.New(&openclaw.Options{
			StateDir: s.home, Password: s.password, Version: buildinfo.Version, Emit: emit, Say: say,
		})
	case opencode.Name:
		return opencode.New(&opencode.Options{Password: s.password, Emit: emit, Say: say})
	default:
		return hermes.New(&hermes.Options{
			Home: s.home, Briefing: harness.HermesBriefing(s.home), Emit: emit, Say: say,
		})
	}
}

// settings reads them. They are nil when chat is off.
func (f *bridgeFlags) settings() (*settings, error) {
	if f.harness == "" {
		return nil, clierrors.UsageFailure("--harness is needed to run the chat bridge", "Use '--harness hermes', '--harness openclaw' or '--harness opencode'")
	}

	named, err := meta.WireWord("--harness", f.harness, "HERMES", "OPENCLAW", "OPENCODE")
	if err != nil {
		return nil, err
	}

	key, err := f.key()
	if err != nil {
		return nil, err
	}

	address := strings.TrimSpace(env.Get(env.ChatRelayURL))
	if address == "" || key == "" {
		return nil, nil //nolint:nilnil // chat is off, which is no failure
	}

	base, err := relay.ParseBase(address)
	if err != nil {
		return nil, clierrors.New(clierrors.ExitConfig, env.ChatRelayURL+" "+err.Error())
	}

	found := &settings{base: base, key: key}

	switch named {
	case "OPENCLAW":
		err = found.ofOpenClaw()
	case "OPENCODE":
		err = found.ofOpenCode()
	default:
		err = found.ofHermes()
	}

	return found, err
}

func (s *settings) ofHermes() error {
	s.harness, s.home = hermes.Name, env.Get(env.HermesHome)

	if s.home == "" {
		return clierrors.New(clierrors.ExitConfig, env.HermesHome+" is not set").
			WithHint("Set it to the folder in which Hermes keeps its files")
	}

	return nil
}

func (s *settings) ofOpenClaw() error {
	s.harness, s.home, s.password = openclaw.Name, env.Get(env.OpenClawStateDir), env.Get(env.OpenClawPassword)

	if s.home == "" {
		return clierrors.New(clierrors.ExitConfig, env.OpenClawStateDir+" is not set").
			WithHint("Set it to the folder in which OpenClaw keeps its files")
	}

	if s.password == "" {
		return clierrors.New(clierrors.ExitConfig, env.OpenClawPassword+" is not set").
			WithHint("Set it to the password of OpenClaw's gateway")
	}

	return nil
}

// ofOpenCode has no folder: OpenCode keeps all that the bridge needs to know.
func (s *settings) ofOpenCode() error {
	s.harness, s.password = opencode.Name, env.Get(env.OpenCodePassword)

	if s.password == "" {
		return clierrors.New(clierrors.ExitConfig, env.OpenCodePassword+" is not set").
			WithHint("Set it to the password of OpenCode's server")
	}

	return nil
}

// key is the content of the file that the flag or the variable names, or else the
// variable that holds the key itself.
func (f *bridgeFlags) key() (string, error) {
	path := meta.PickFlagOrEnv(f.keyFile, env.ChatKeyFile, "")
	if path == "" {
		return strings.TrimSpace(env.Get(env.ChatKey)), nil
	}

	content, err := safeio.ReadFile(path)
	if err != nil {
		return "", clierrors.Wrap(clierrors.ExitConfig, "Cannot read the key of the relay", err)
	}

	return strings.TrimSpace(string(content)), nil
}
