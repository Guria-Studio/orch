package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/workspace/daemon"
)

// newWorkspaceCmd is the remote workspace's server side (arch 002, C4):
// `orch workspace serve`, the per-user daemon, and `orch workspace attach
// --stdio`, the bridge the desktop runs over ssh. Hidden: the IDE runs them,
// nobody types them.
//
// This is F5.1.T6's skeleton. F5.3 adds the rest of C4's rules: a second
// serve exiting 0 (T1), the /tmp fallback for a socket path past 100 bytes
// (T1), attach starting serve detached when there is no daemon (T2).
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
			logger := log.New(cmd.ErrOrStderr(), "orch workspace: ", log.LstdFlags)
			if err := serveWorkspace(ctx, daemon.Options{
				Socket:  socket,
				Home:    home,
				Version: version,
				// Build, the install key, comes with the install layout
				// (F5.5) and the version check (F5.3.T4).
				Logf: logger.Printf,
			}); err != nil {
				return fmt.Errorf("orch workspace serve: %w", err)
			}
			return nil
		},
	}
}

// serveWorkspace runs a daemon for opts until ctx ends, then drains it:
// stops accepting, ends its sessions, removes the socket. It logs "serving
// on <socket>" once the socket accepts, which is what tells a script, or
// the log a detached daemon writes (F5.3.T2), that it is up.
func serveWorkspace(ctx context.Context, opts daemon.Options) error {
	if opts.Logf == nil {
		opts.Logf = log.Printf
	}
	d, err := daemon.New(opts)
	if err != nil {
		return err
	}
	ln, err := daemon.Listen(opts.Socket)
	if err != nil {
		return err
	}
	opts.Logf("serving on %s", opts.Socket)
	return d.ServeListener(ctx, ln)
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
			_, socket, err := workspaceSocket()
			if err != nil {
				return fmt.Errorf("orch workspace attach: %w", err)
			}
			ctx, stop := signal.NotifyContext(cmd.Context(), syscall.SIGTERM, syscall.SIGHUP, os.Interrupt)
			defer stop()
			return attachWorkspace(ctx, socket, cmd.InOrStdin(), cmd.OutOrStdout())
		},
	}
	cmd.Flags().BoolVar(&stdio, "stdio", false, "carry the connection on stdin and stdout (the only mode)")
	return cmd
}

// attachWorkspace bridges in and out to the daemon on socket until either
// side closes. It holds no state, so a signal (the ssh session dropping)
// only ends the bridge: the daemon and its sessions go on.
func attachWorkspace(ctx context.Context, socket string, in io.Reader, out io.Writer) error {
	err := daemon.Attach(ctx, socket, in, out)
	if err != nil && ctx.Err() != nil && errors.Is(err, ctx.Err()) {
		return errors.New("orch workspace attach: stopped by a signal; the daemon goes on")
	}
	if err != nil {
		return fmt.Errorf("orch workspace attach: %w", err)
	}
	return nil
}

// workspaceSocket is this user's home and the daemon's socket in it,
// $HOME/.orch/run/ws.sock: the one path serve listens on and attach dials.
func workspaceSocket() (home, socket string, err error) {
	home, err = os.UserHomeDir()
	if err != nil {
		return "", "", fmt.Errorf("no home directory for the workspace socket: %w", err)
	}
	return home, filepath.Join(home, ".orch", "run", "ws.sock"), nil
}
