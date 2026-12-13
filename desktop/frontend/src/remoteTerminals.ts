import { Call } from "@wailsio/runtime";

// Terminals.OpenHome / Attach / Detach (desktop/terminal.go, F5.1.T8), called
// by name until T8 regenerates the bindings; then these become Terminals.* calls.
const NAME = "github.com/Guria-Studio/orch/desktop.Terminals.";

/** Opens a login shell in the server's home; returns its id ("<server>:<id>"). */
export const openHome = (server: string, cols: number, rows: number): Promise<string> =>
  Call.ByName(NAME + "OpenHome", server, cols, rows) as Promise<string>;
/** Replays the terminal's backlog from offset `from`, then streams it as "terminal" events. */
export const attach = (id: string, from: number): Promise<void> => Call.ByName(NAME + "Attach", id, from) as Promise<void>;
/** Stops the stream; the shell stays alive on the server. */
export const detach = (id: string): Promise<void> => Call.ByName(NAME + "Detach", id) as Promise<void>;
