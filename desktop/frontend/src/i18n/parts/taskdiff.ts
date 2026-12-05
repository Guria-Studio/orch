import type { Shape } from "./shape";

// The task diff (desktop/taskdiff*.go): the reasons Git.TaskSource,
// Git.TaskDiff and Git.TaskDiffFile give when there is nothing to compare
// (the code.<code> convention of src/coded.ts). git.no_base and
// git.no_merge_base are emitted once the list is filled (F4.2). git.timeout
// and git.missing, which a side's git call can also give, live in scm.ts.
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
  "code.git.bad_source": "a task diff has nothing to read from a source of kind {kind}",
  "code.git.bad_status": "{status} is not a change status",
  "code.git.bad_path": "{path} is not a file the task diff can show",
  "code.git.show_failed": "git could not read {path} at {commit}",
  "code.git.read_timeout": "reading {path} from the task's worktree took too long",
  "code.git.read_failed": "{path} could not be read from the task's worktree",
  "code.git.not_regular": "{path} is not a regular file",
  "code.git.outside_worktree": "{path} leads outside the task's worktree",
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
  "code.git.bad_source": "un diff de tarea no tiene nada que leer de un origen de tipo {kind}",
  "code.git.bad_status": "{status} no es un estado de cambio",
  "code.git.bad_path": "{path} no es un archivo que el diff de la tarea pueda mostrar",
  "code.git.show_failed": "git no pudo leer {path} en {commit}",
  "code.git.read_timeout": "leer {path} del worktree de la tarea tardó demasiado",
  "code.git.read_failed": "no se pudo leer {path} del worktree de la tarea",
  "code.git.not_regular": "{path} no es un archivo regular",
  "code.git.outside_worktree": "{path} lleva fuera del worktree de la tarea",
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
  "code.git.bad_source": "um diff de tarefa não tem nada para ler de uma origem do tipo {kind}",
  "code.git.bad_status": "{status} não é um status de alteração",
  "code.git.bad_path": "{path} não é um arquivo que o diff da tarefa possa mostrar",
  "code.git.show_failed": "o git não conseguiu ler {path} em {commit}",
  "code.git.read_timeout": "ler {path} do worktree da tarefa demorou demais",
  "code.git.read_failed": "não foi possível ler {path} do worktree da tarefa",
  "code.git.not_regular": "{path} não é um arquivo regular",
  "code.git.outside_worktree": "{path} leva para fora do worktree da tarefa",
} satisfies Shape<typeof en>;
