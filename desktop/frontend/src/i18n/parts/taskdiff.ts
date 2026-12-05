import type { Shape } from "./shape";

// The task diff (desktop/taskdiff*.go): the reasons Git.TaskSource,
// Git.TaskDiff and Git.TaskDiffFile give when there is nothing to compare
// (the code.<code> convention of src/coded.ts). git.no_base and
// git.no_merge_base are emitted once the list is filled (F4.2).
export const en = {
  "code.git.bad_ref": "{ref} is not a valid branch name or commit",
  "code.git.bad_task_id": "{task} is not a task id",
  "code.git.no_base": "the base branch {base} was not found, on origin or locally",
  "code.git.no_merge_base": "the task has no commit in common with {base}",
  "code.git.task_no_source": "task {task} has no worktree or branch to compare",
  "code.git.config_unreadable": "the project's config {file} could not be read",
  "code.git.config_invalid": "the project's config is not valid",
  "code.git.config_too_large": "the project's config {file} is over {limit} bytes",
  "code.git.config_timeout": "reading the project's config took too long",
  "code.git.list_failed": "git could not list the task's changed files ({step})",
};

export const es = {
  "code.git.bad_ref": "{ref} no es un nombre de rama ni un commit válido",
  "code.git.bad_task_id": "{task} no es un id de tarea",
  "code.git.no_base": "no se encontró la rama base {base}, ni en origin ni en local",
  "code.git.no_merge_base": "la tarea no tiene ningún commit en común con {base}",
  "code.git.task_no_source": "la tarea {task} no tiene worktree ni rama que comparar",
  "code.git.config_unreadable": "no se pudo leer la configuración del proyecto {file}",
  "code.git.config_invalid": "la configuración del proyecto no es válida",
  "code.git.config_too_large": "la configuración del proyecto {file} supera los {limit} bytes",
  "code.git.config_timeout": "leer la configuración del proyecto tardó demasiado",
  "code.git.list_failed": "git no pudo listar los archivos cambiados de la tarea ({step})",
} satisfies Shape<typeof en>;

export const pt = {
  "code.git.bad_ref": "{ref} não é um nome de branch nem um commit válido",
  "code.git.bad_task_id": "{task} não é um id de tarefa",
  "code.git.no_base": "a branch base {base} não foi encontrada, nem no origin nem localmente",
  "code.git.no_merge_base": "a tarefa não tem nenhum commit em comum com {base}",
  "code.git.task_no_source": "a tarefa {task} não tem worktree nem branch para comparar",
  "code.git.config_unreadable": "não foi possível ler a configuração do projeto {file}",
  "code.git.config_invalid": "a configuração do projeto não é válida",
  "code.git.config_too_large": "a configuração do projeto {file} passa de {limit} bytes",
  "code.git.config_timeout": "ler a configuração do projeto demorou demais",
  "code.git.list_failed": "o git não conseguiu listar os arquivos alterados da tarefa ({step})",
} satisfies Shape<typeof en>;
