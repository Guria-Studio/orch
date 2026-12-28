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

// English, the source dictionary. Each surface keeps its messages in
// parts/<surface>.ts, English beside its translations; this file is the
// whole dictionary every key is typed against.
export const en = {
  ...common.en,
  ...chat.en,
  ...scm.en,
  ...files.en,
  ...browser.en,
  ...skills.en,
  ...shell.en,
  ...settings.en,
  ...tasks.en,
  ...usage.en,
  ...delivery.en,
  ...tests.en,
  ...home.en,
  ...worktrees.en,
  ...navigation.en,
  ...taskdiff.en,
  ...remote.en,
  ...toasts.en,
  ...addproject.en,
  ...show.en,
  ...rail.en,
  ...agentsPanel.en,
  ...projects.en,
  ...rows.en,
  ...canvas.en,
  ...statusbar.en,
  ...hiding.en,
  ...findings.en,
  ...telemetry.en,
};
