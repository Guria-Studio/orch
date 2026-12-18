import { Terminals } from "../bindings/github.com/Guria-Studio/orch/desktop";

// Terminals.OpenHome / Attach / Detach (desktop/terminal.go), through the
// generated bindings. Never Call.ByName with the module path: Wails binds the
// methods of package main as "main.Terminals.*" (bindingNames.test.ts).

/** Opens a login shell in the server's home; returns its id ("<server>:<id>"). */
export const openHome = (server: string, cols: number, rows: number): Promise<string> =>
  Terminals.OpenHome(server, cols, rows);
/** Replays the terminal's backlog from offset `from`, then streams it as "terminal" events. */
export const attach = (id: string, from: number): Promise<void> => Terminals.Attach(id, from);
/** Stops the stream; the shell stays alive on the server. */
export const detach = (id: string): Promise<void> => Terminals.Detach(id);
