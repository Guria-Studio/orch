package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/update"
	"github.com/Guria-Studio/orch/internal/workspace/daemon"
	"github.com/Guria-Studio/orch/internal/workspace/sshx"
)

// newWorkspaceCmd is the remote workspace's server side (arch 002, C4):
// `orch workspace serve`, the per-user daemon, and `orch workspace attach
// --stdio`, the bridge the desktop runs over ssh. Hidden: the IDE runs them,
// nobody types them.
//
// A second serve exits 0 and a socket path past 100 bytes falls back to
// /tmp/orch-<uid>/ (F5.3.T1); with no daemon, attach starts serve detached,
// logging to ~/.orch/log/workspace.log (F5.3.T2).
func newWorkspaceCmd(version string) *cobra.Command {
	ws := &cobra.Command{
		Use:    "workspace",
		Short:  "The remote workspace's daemon and its ssh bridge (internal: run by the desktop)",
		Hidden: true,
	}
	ws.AddCommand(newWorkspaceServeCmd(version), newWorkspaceAttachCmd())
	return ws
}

func newWorkspaceServeCmd(version string) *cobra.Command {
	return &cobra.Command{
		Use:    "serve",
		Short:  "Run this user's workspace daemon on ~/.orch/run/ws.sock until SIGTERM or SIGINT",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			home, socket, err := workspaceSocket()
			if err != nil {
				return fmt.Errorf("orch workspace serve: %w", err)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM, os.Interrupt)
			defer stop()
			logOut := cmd.ErrOrStderr()
			// Started detached by attach, its stderr is the workspace log:
			// it logs through a rotating writer on it, so a daemon that
			// runs for weeks keeps the log at two files of 1 MiB. (A crash
			// trace goes to the stderr file, which a rotation leaves as
			// workspace.log.1.)
			if f, ok := logOut.(*os.File); ok && daemon.IsLog(f, home) {
				if rl, err := daemon.OpenLog(daemon.LogPath(home)); err == nil {
					defer func() { _ = rl.Close() }() // the last line is written; nothing to flush
					logOut = rl
				}
			}
			logger := log.New(logOut, "orch workspace: ", log.LstdFlags)
			exe, _ := os.Executable() // "": not an install, the build is unknown
			if err := serveWorkspace(ctx, workspaceDaemonOptions(home, socket, version, exe, logger.Printf)); err != nil {
				return fmt.Errorf("orch workspace serve: %w", err)
			}
			return nil
		},
	}
}

// workspaceDaemonOptions is what `orch workspace serve` runs the daemon
// with. Build, the install key its HELLO carries, is the key of the
// ~/.orch/bin/<key>/orch that exe is (sshx.InstalledKey): the desktop runs
// that binary over ssh and the attach starts the daemon from it, so a daemon
// the desktop installed matches the desktop's key. Any other executable (a
// dev build, a release on PATH) has build "", which no desktop matches: the
// desktop replaces it on connect with the installed one.
func workspaceDaemonOptions(home, socket, version, exe string, logf func(string, ...any)) daemon.Options {
	return daemon.Options{
		Socket:  socket,
		Home:    home,
		Version: version,
		Build:   sshx.InstalledKey(home, exe),
		Logf:    logf,
		// orch.http's dashboard: the operator portfolio over the folder
		// registry, reopened on folders.sync. Injected here so daemon does
		// not import cli (arch 002, C4 Portfolio); orch.db is opened by it,
		// on this machine only (NFR-6).
		Portfolio: PortfolioHandler,
		// This server's own answer about error reports; the daemon adds the
		// connected computers'. No project: the daemon is in none.
		Telemetry: func() telemetry.Conditions {
			return telemetryConditions(update.IsRelease(version), false, nil)
		},
		// The daemon's crash is written down only while a report may leave.
		TelemetryChanged: func(c telemetry.Conditions) {
			if may, _ := telemetry.MaySend(c); may {
				capture.Arm()
			} else {
				capture.Disarm()
			}
		},
	}
}

// serveWorkspace runs a daemon for opts until ctx ends, then drains it:
// stops accepting, ends its sessions, removes the socket. It logs "serving
// on <socket>" once the socket accepts, which is what tells a script, or
// the log a detached daemon writes (F5.3.T2), that it is up. When another
// daemon of this user already runs it returns nil: serve exits 0.
func serveWorkspace(ctx context.Context, opts daemon.Options) error {
	if opts.Logf == nil {
		opts.Logf = log.Printf
	}
	return daemon.Serve(ctx, opts)
}

func newWorkspaceAttachCmd() *cobra.Command {
	var stdio bool
	cmd := &cobra.Command{
		Use:    "attach --stdio",
		Short:  "Bridge stdin and stdout to this user's workspace daemon (what the desktop runs over ssh)",
		Hidden: true,
		Args:   cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if !stdio {
				return withExitCode(2, errors.New("orch workspace attach: pass --stdio, the only mode (stdin and stdout carry the connection)"))
			}
			home, socket, err := workspaceSocket()
			if err != nil {
				return fmt.Errorf("orch workspace attach: %w", err)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM, syscall.SIGHUP, os.Interrupt)
			defer stop()
			return attachOrStartWorkspace(ctx, socket, daemon.TokenPath(home), daemon.StartServe(home), cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&stdio, "stdio", false, "carry the connection on stdin and stdout (the only mode)")
	return cmd
}

// attachWorkspace bridges in and out to the daemon on socket, presenting
// the token in tokenFile (daemon.TokenPath), until either side closes. It holds no state, so a signal (the ssh session dropping)
// only ends the bridge: the daemon and its sessions go on. With no daemon it
// fails naming the socket; the command uses attachOrStartWorkspace.
func attachWorkspace(ctx context.Context, socket, tokenFile string, in io.Reader, out io.Writer) error {
	return attachErr(ctx, daemon.Attach(ctx, socket, tokenFile, in, out))
}

// attachOrStartWorkspace is attachWorkspace that, with no daemon on socket,
// runs start (`orch workspace serve` detached, logging to
// ~/.orch/log/workspace.log) and waits up to 5 s for it to answer; one that
// does not is remote.timeout (F5.3.T2).
func attachOrStartWorkspace(ctx context.Context, socket, tokenFile string, start func() error, in io.Reader, out io.Writer) error {
	return attachErr(ctx, daemon.AttachOrStart(ctx, socket, tokenFile, start, in, out))
}

// attachErr is the attach's error as the command reports it.
func attachErr(ctx context.Context, err error) error {
	if err != nil && ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return errors.New("orch workspace attach: stopped by a signal; the daemon goes on")
	}
	if err != nil {
		return fmt.Errorf("orch workspace attach: %w", err)
	}
	return nil
}

// workspaceSocket is this user's home and the daemon's socket for it,
// $HOME/.orch/run/ws.sock, or /tmp/orch-<uid>/ws.sock when that path is
// past 100 bytes (daemon.SocketPath): the one path serve listens on and
// attach dials.
func workspaceSocket() (home, socket string, err error) {
	home, err = os.UserHomeDir()
	if err != nil {
		return "", "", fmt.Errorf("no home directory for the workspace socket: %w", err)
	}
	return home, daemon.SocketPath(home), nil
}
