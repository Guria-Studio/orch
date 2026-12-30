import type { Shape } from "./shape";

// Task worktrees in the shell: the buttons and the reasons Files gives when a
// worktree cannot be opened (desktop/worktrees.go; the code.<code> convention
// of src/coded.ts).
export const en = {
  "worktrees.open": "Open worktree",
  "worktrees.open_terminal": "Open terminal",
  "worktrees.none": "This task has no worktree yet.",
  "worktrees.title": "Worktrees",
  "worktrees.row_open": "Open",
  "worktrees.open_pull_request": "Open pull request",
  "worktrees.none_project": "No task worktrees.",
  "worktrees.truncated": "The list is cut short: not every worktree is shown.",
  "code.files.not_added": "{root} is not one of the folders added to orch. Add it first.",
  "code.files.not_a_worktree": "{root} is not a task worktree of an orch project.",
  "code.files.worktree_gone": "The worktree {root} no longer exists.",
};

export const es = {
  "worktrees.open": "Abrir worktree",
  "worktrees.open_terminal": "Abrir terminal",
  "worktrees.none": "Esta tarea todavía no tiene worktree.",
  "worktrees.title": "Worktrees",
  "worktrees.row_open": "Abrir",
  "worktrees.open_pull_request": "Abrir pull request",
  "worktrees.none_project": "Sin worktrees de tareas.",
  "worktrees.truncated": "La lista está recortada: no se muestran todos los worktrees.",
  "code.files.not_added": "{root} no es una de las carpetas agregadas a orch. Agrégala primero.",
  "code.files.not_a_worktree": "{root} no es un worktree de tarea de un proyecto de orch.",
  "code.files.worktree_gone": "El worktree {root} ya no existe.",
} satisfies Shape<typeof en>;

export const pt = {
  "worktrees.open": "Abrir worktree",
  "worktrees.open_terminal": "Abrir terminal",
  "worktrees.none": "Esta tarefa ainda não tem worktree.",
  "worktrees.title": "Worktrees",
  "worktrees.row_open": "Abrir",
  "worktrees.open_pull_request": "Abrir pull request",
  "worktrees.none_project": "Sem worktrees de tarefas.",
  "worktrees.truncated": "A lista foi cortada: nem todos os worktrees são mostrados.",
  "code.files.not_added": "{root} não é uma das pastas adicionadas ao orch. Adicione-a primeiro.",
  "code.files.not_a_worktree": "{root} não é um worktree de tarefa de um projeto do orch.",
  "code.files.worktree_gone": "O worktree {root} não existe mais.",
} satisfies Shape<typeof en>;
