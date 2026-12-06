import type { Shape } from "./shape";

// The remote workspace (internal/workspace, docs/arch/002-remote-workspace.md
// *Coded messages*): the codes the seam and the server side give, under the
// code.<code> convention of src/coded.ts. Each English sentence is the Go
// side's own text with its params in braces;
// internal/workspace/codes_test.go checks that every code the seam emits has
// a message here in en, es and pt.
export const en = {
  "code.remote.bad_target": "not a valid remote folder: {target}",
};

export const es = {
  "code.remote.bad_target": "no es una carpeta remota válida: {target}",
} satisfies Shape<typeof en>;

export const pt = {
  "code.remote.bad_target": "não é uma pasta remota válida: {target}",
} satisfies Shape<typeof en>;
