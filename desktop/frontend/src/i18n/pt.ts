import type { Dictionary } from ".";
import * as common from "./parts/common";
import * as chat from "./parts/chat";
import * as scm from "./parts/scm";
import * as files from "./parts/files";
import * as browser from "./parts/browser";
import * as skills from "./parts/skills";
import * as shell from "./parts/shell";
import * as settings from "./parts/settings";
import * as tasks from "./parts/tasks";
import * as usage from "./parts/usage";
import * as delivery from "./parts/delivery";
import * as tests from "./parts/tests";
import * as home from "./parts/home";
import * as worktrees from "./parts/worktrees";
import * as navigation from "./parts/navigation";
import * as taskdiff from "./parts/taskdiff";
import * as remote from "./parts/remote";
import * as toasts from "./parts/toasts";
import * as addproject from "./parts/addproject";
import * as show from "./parts/show";
import * as rail from "./parts/rail";
import * as agentsPanel from "./parts/agentsPanel";
import * as projects from "./parts/projects";
import * as rows from "./parts/rows";
import * as canvas from "./parts/canvas";
import * as statusbar from "./parts/statusbar";
import * as hiding from "./parts/hiding";
import * as findings from "./parts/findings";
import * as telemetry from "./parts/telemetry";

// Português do Brasil, com você, como o dashboard (web/src/i18n/pt.ts) e
// docs/MANUAL.pt.md. Nomes de marca, comandos, flags, caminhos e chaves de
// config ficam como estão (orch, Claude, Codex, Git, ACP, MCP, PATH…).
//
// Glossário (use igual em todas as superfícies):
//   agent → agente · conversation → conversa · chat → chat
//   folder → pasta · project → projeto · file → arquivo · task → tarefa
//   tab → aba · settings → Ajustes · sidebar → barra lateral
//   usage → uso · quota → cota · spend → gasto · budget → orçamento
//   tool call → chamada de ferramenta · permission → permissão · prompt → prompt
//   queue → fila · send → enviar · stop → parar · mention → menção
//   Trash → Lixeira · Finder → Finder · browser → navegador
//   start page → página inicial · share → compartilhar · tunnel → túnel
//   note → nota · graph → grafo · skill → skill
//   token, URL, commit, diff, push, pull → igual · hunk → bloco
//   branch → branch · staged → preparadas · stage → preparar
//   unstage → remover da preparação · discard → descartar
//   untracked → não rastreados · working tree → árvore de trabalho
//   run (do orch) → execução · blocked → bloqueada · in progress → em andamento
//   done → concluída · add → adicionar · merge → mesclar, mesclagem
//   o computador do app → este Mac · um remoto → servidor
export const pt = {
  ...common.pt,
  ...chat.pt,
  ...scm.pt,
  ...files.pt,
  ...browser.pt,
  ...skills.pt,
  ...shell.pt,
  ...settings.pt,
  ...tasks.pt,
  ...usage.pt,
  ...delivery.pt,
  ...tests.pt,
  ...home.pt,
  ...worktrees.pt,
  ...navigation.pt,
  ...taskdiff.pt,
  ...remote.pt,
  ...toasts.pt,
  ...addproject.pt,
  ...show.pt,
  ...rail.pt,
  ...agentsPanel.pt,
  ...projects.pt,
  ...rows.pt,
  ...canvas.pt,
  ...statusbar.pt,
  ...hiding.pt,
  ...findings.pt,
  ...telemetry.pt,
} satisfies Dictionary;
