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

// Español neutro con tú, como el dashboard (web/src/i18n/es.ts) y
// docs/MANUAL.es.md. Nombres de marca, comandos, flags, rutas y claves de
// config quedan como están (orch, Claude, Codex, Git, ACP, MCP, PATH…).
//
// Glosario (úsalo igual en todas las superficies):
//   agent → agente · conversation → conversación · chat → chat
//   folder → carpeta · project → proyecto · file → archivo · task → tarea
//   tab → pestaña · settings → Ajustes · sidebar → barra lateral
//   usage → uso · quota → cuota · spend → gasto · budget → presupuesto
//   tool call → llamada a herramienta · permission → permiso · prompt → prompt
//   queue → cola · send → enviar · stop → detener · mention → mención
//   Trash → Papelera · Finder → Finder · browser → navegador
//   start page → página de inicio · share → compartir · tunnel → túnel
//   note → nota · graph → grafo · skill → skill
//   token, URL, commit, diff, push, pull → igual · hunk → bloque
//   branch → rama · staged → preparados · stage → preparar
//   unstage → quitar de preparados · discard → descartar
//   untracked → sin seguimiento · working tree → árbol de trabajo
//   run (de orch) → ejecución · blocked → bloqueada · in progress → en curso
//   done → hecha · add → agregar · merge → fusionar, fusión
//   la computadora de la app → este Mac · una remota → servidor
export const es = {
  ...common.es,
  ...chat.es,
  ...scm.es,
  ...files.es,
  ...browser.es,
  ...skills.es,
  ...shell.es,
  ...settings.es,
  ...tasks.es,
  ...usage.es,
  ...delivery.es,
  ...tests.es,
  ...home.es,
  ...worktrees.es,
  ...navigation.es,
  ...taskdiff.es,
  ...remote.es,
  ...toasts.es,
  ...addproject.es,
  ...show.es,
  ...rail.es,
  ...agentsPanel.es,
  ...projects.es,
  ...rows.es,
  ...canvas.es,
  ...statusbar.es,
  ...hiding.es,
  ...findings.es,
  ...telemetry.es,
} satisfies Dictionary;
