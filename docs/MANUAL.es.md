# orch — Manual de usuario paso a paso (CLI en Go)

> También disponible en: [English](MANUAL.en.md) · [Português](MANUAL.pt.md)
>
> Este manual documenta el binario **Go** de `orch`, la reescritura como
> binario único. Cada comando de abajo es la salida real de `orch --help` sobre
> un binario compilado; la referencia completa de flags está en
> [`CLI.md`](CLI.md), que es la fuente de verdad con la que este manual se
> mantiene sincronizado. ¿Buscas el `orch` antiguo en Python? Mira
> [Python legacy](#python-legacy) al final.

**orch corre agentes de IA como un equipo y le muestra a tu cliente una página
en vivo, no un hilo de estado.** Es para freelancers y agencias que construyen
con IA: divide el trabajo en un grafo de tareas, corre cada una en la CLI de
agente de código a la que la ruteas, en paralelo, y mantiene una página que tu
cliente puede abrir para ver cómo va el trabajo. ¿Sin cliente? La misma página
es tu propio tablero de estado.

```bash
curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh
cd my-project                        # a git repository
orch start "what you want to build"
```

`orch start` configura el proyecto con las CLIs de IA que encuentra, deja que
claude (o codex) planifique la idea contigo, estima el plan y corre las primeras tareas
con el dashboard abierto. El resto de este manual es ese mismo camino paso a
paso, y lo que viene después: `orch run` para las tareas que quedan,
`orch dashboard` para seguir y revisar el trabajo, y `orch publish` para la
página del cliente.

**Tiempo total de setup**: ~2 minutos (un `curl | sh`, sin Python, sin venv).
**Tiempo por feature**: unos minutos escribiendo el spec + ejecución desatendida.

---

## Contenido

1. [Instalación](#1-instalación)
2. [Crear un proyecto nuevo](#2-crear-un-proyecto-nuevo)
3. [Escribir specs y atomizarlos en tasks.json](#3-escribir-specs-y-atomizarlos-en-tasksjson)
4. [Revisar el plan antes de correrlo](#4-revisar-el-plan-antes-de-correrlo)
5. [Run — despachar tareas a los agentes de IA](#5-run--despachar-tareas-a-los-agentes-de-ia)
6. [Abrir el dashboard](#6-abrir-el-dashboard)
7. [Inspeccionar una corrida: status, tasks, events, logs](#7-inspeccionar-una-corrida-status-tasks-events-logs)
8. [Arreglar cosas a mano: task set, task-status, reset](#8-arreglar-cosas-a-mano-task-set-task-status-reset)
9. [El router de modelos](#9-el-router-de-modelos)
10. [Inspeccionar la config](#10-inspeccionar-la-config)
11. [MCP — que un agente maneje orch directamente](#11-mcp--que-un-agente-maneje-orch-directamente)
12. [Instalar los skills de orch](#12-instalar-los-skills-de-orch)
13. [Cuando algo falla](#13-cuando-algo-falla)
14. [Actualizar orch](#14-actualizar-orch)
15. [Funciones por capa](#15-funciones-por-capa)
16. [Python legacy](#python-legacy)

---

## 1. Instalación

```bash
curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh
```

Descarga el tarball correcto para `linux`/`darwin` × `amd64`/`arm64` desde el
último GitHub Release, verifica su checksum e instala en `~/.local/bin`
(`INSTALL_DIR=...` para cambiarlo). Sin toolchain de Go, sin Python, sin
dependencias que resolver: `orch` es un binario estático. Una descarga cuyo
checksum no se puede comprobar, o no coincide, no se instala.

O desde el código, solo la CLI (`go install github.com/Guria-Studio/orch/cmd/orch@latest`, Go ≥ 1.26): se compila sin los bundles web, así que `orch dashboard` y `orch publish` necesitan el script o un tarball del release.

O descarga un tarball directamente de
[la página de Releases](https://github.com/Guria-Studio/orch/releases) y pon
`orch` en tu `PATH` a mano. Mira [`RELEASING.md`](RELEASING.md) para el esquema
completo de tags y cómo se construyen los releases.

Los archivos de cada release llevan una attestation firmada de build
provenance: la prueba de que el workflow de release de este repositorio los
construyó desde ese tag. Con la [CLI de GitHub](https://cli.github.com),
comprueba un tarball que descargaste:

```bash
gh attestation verify orch_vX.Y.Z_linux_amd64.tar.gz --repo Guria-Studio/orch
```

o deja que el script lo compruebe:
`curl -fsSL …/install.sh | ORCH_VERIFY_ATTESTATION=1 sh`.

Verifica:

```bash
orch --version
orch --help
```

`orch --help` lista los comandos por capa: *Start a project*, *Run tasks*,
*Follow progress*, *Deliver results*, *Integrations*, *Advanced*.

### CLIs de IA que necesitas

Al menos **una** de estas en tu `PATH`, autenticada con una suscripción o una
API key. orch despacha a las ocho, y un mismo proyecto puede mezclarlas: cada
tarea va a la CLI a la que rutea su modelo ([§9](#9-el-router-de-modelos)):

- **`claude`** — Claude Code CLI (Anthropic)
- **`codex`** — Codex CLI (OpenAI)
- **`gemini`** — Gemini CLI (Google)
- **`opencode`** — OpenCode (cualquier proveedor que tenga configurado)
- **`agy`** — Antigravity CLI (Google; varias familias de modelos detrás de una sola CLI)
- **`muse`** — Muse Code (Meta). orch lo corre sin aprobaciones y sin su
  sandbox (`--approval-mode never --disable-sandbox`), para que el agente
  pueda reportar su tarea terminada
- **`pi`** — pi coding agent (cualquier proveedor que tenga configurado). No
  tiene prompts de permisos ni MCP: sus agentes reportan con
  `scripts/task-finish.sh`
- **`acp`** — cualquier agente [Agent Client Protocol](https://agentclientprotocol.com),
  a través del puente propio de orch (`orch acp run`): el `cli_model` de la
  ruta nombra al agente

Solo necesitas las CLIs a las que rutean tus tareas.

Para dejar las tareas pequeñas a un modelo abierto, más barato, sigue la
[guía de modelos abiertos](OPEN-MODELS.es.md) ([en](OPEN-MODELS.en.md) ·
[pt](OPEN-MODELS.pt.md)).

Corre `orch doctor` cuando quieras para ver qué está realmente disponible;
mira [§13](#13-cuando-algo-falla).

---

## 2. Crear un proyecto nuevo

**El camino corto**: en un repositorio git, `orch start "lo que quieres construir"`
hace toda esta sección y la §3 por ti: crea el proyecto con las CLIs de tu
PATH, instala los skills de planificación, deja que claude planifique la idea
contigo (`/orch-plan`; planifica codex cuando el modelo premium del proyecto es
de codex o claude no está instalado, y sin ninguno de los dos start se detiene
antes de escribir nada), valida y estima el plan, y ofrece correr las dos
primeras tareas con el dashboard abierto. El resto de esta sección es el mismo
camino paso a paso.

```bash
orch init ~/work/my-app --template python-api
```

```
$ orch init --help
Scaffold a new orch project.

With no arguments, asks three questions (project id, template, confirm) and shows everything it is about to write before writing any of it; --advanced asks the rest.
The project goes in the current directory, with the default models of the AI CLIs on PATH.
With a path or any of the flags below, scaffolds directly.

Templates: chatbot-whatsapp, data-pipeline, expo-mobile, nextjs-saas, python-api

Usage:
  orch init [PATH] [flags]

Flags:
      --advanced              Also ask the project root, state backend, budget preset, spec root, tier models and openspec layout
      --force                 Overwrite an existing project's files
  -h, --help                  help for init
      --no-permissions        Do not allow orch's agent rules in the settings of the CLIs the project uses; orch claude-permissions / orch agy-permissions add them later
      --no-report-findings    Write report_findings.enabled: false, the default (kept for scripts that pass it)
      --project-name string   Name used in generated files; default = the directory name
      --report-findings       Write report_findings.enabled: true: agents queue the bugs they find in orch, and you review each before it is sent (off by default)
      --sdd                   Also scaffold the openspec/ layout
      --template string       Project template (chatbot-whatsapp, data-pipeline, expo-mobile, nextjs-saas, python-api); omit for a blank project
```

Córrelo **sin argumentos**, en el directorio de tu proyecto, y hace tres
preguntas: project id (por defecto, el nombre del directorio), template (por
defecto, blank) y la confirmación. Con Enter en todas te queda un proyecto que
corre. Escribe en el **directorio actual**, elige los modelos por defecto entre
las CLIs de IA que encuentra en el `PATH` (primero claude, después codex,
gemini, opencode, agy, muse, pi) y escribe la rama de tu repositorio como
`dispatch.base_branch`. `orch init --advanced` pregunta además el root, el
backend de estado, el preset de presupuesto, el spec root, los modelos por tier
y el layout openspec.

```bash
orch init
```

Eso escribe `.orchestrator/config.yaml`, `.orchestrator/model_router.yaml`,
`tasks.json` y (con `--sdd`) un layout `openspec/`. También escribe un
`.mcp.json` que apunta a `orch mcp` (mira [§11](#11-mcp--que-un-agente-maneje-orch-directamente)),
que se deja intacto en un nuevo `init`, `--force` incluido, porque puede que ya
liste otros servidores MCP del proyecto.

Un agente reporta su tarea con `scripts/task-finish.sh` /
`task-block.sh` y las herramientas MCP de orch, y una CLI que corre headless
rechaza lo que no tiene una regla. Por eso `orch init` y `orch start`
**otorgan por defecto los permisos básicos de orch** a cada CLI a la que rutea
el proyecto y que está en tu `PATH`: nunca a una que no usa, y solo esas reglas
acotadas, nunca un flag para saltarse los permisos. Las de claude van en el
`.claude/settings.json` del proyecto; las de agy, en
`~/.gemini/antigravity-cli/settings.json` (fuera del proyecto, así que imprime
la ruta y cada regla agregada). El wizard pregunta y Enter acepta; `init` en
modo batch y `start --yes` las escriben directamente. `--no-permissions` no
escribe nada y nombra `orch claude-permissions` / `orch agy-permissions`, que
las agregan después. codex, opencode y muse no necesitan nada escrito;
`orch doctor` informa de cada CLI (gemini como desconocida). gemini rechaza una
carpeta que no le dijeron que es de confianza, y cada tarea corre en un
worktree nuevo, así que orch define `GEMINI_CLI_TRUST_WORKSPACE=true` en cada
despacho de gemini; ponla en `false` en tu entorno para mantener ese control.

Las reglas de orch no alcanzan para que un agente de claude verifique su
trabajo: si su Done-when es que pasen los tests, necesita correr `pnpm`, `uv`
o `docker compose` y claude se los rechaza. `orch doctor` (`claude.toolchain`)
y `orch run` comparan cada comando que corren los checks del proyecto
(`verify.commands`, o los que verify detecta si no hay), con sus argumentos,
con las reglas deny, ask y allow, en ese orden como claude; nombran la regla
de cada comando que claude no recibiría y los comandos que una regla deny o ask rechaza
(un agente headless no puede responder un ask). `orch claude-permissions` agrega
las que faltan después de preguntar; una regla deny o ask la quitas tú. `init`
y `start` nunca las escriben por su cuenta.

Después `orch claude-permissions` ofrece lo demás que falta, por grupos: listar y
contar archivos y las herramientas de este proyecto (recomendados), leer el
contenido de archivos (una vez rechazado), páginas web, editar archivos y los
checks en otras formas (tú decides), otros programas,
borrar archivos y salir del proyecto (riesgosos). Incluye lo rechazado en corridas anteriores. `--recommended`
agrega los grupos recomendados sin preguntar. Lo que concedes llega al
siguiente intento de cualquier tarea, esté en un commit o no; solo una persona
puede conceder, nunca un agente ni una corrida.

Los agentes reciben solo lo que aprobaste (queda en tu propio
`~/.orch/claude-grants.json`): los settings del proyecto no aprueban nada por
sí solos, así que después de actualizar corre `orch claude-permissions` una
vez. Una vez que respondiste, lo que no aprobaste queda prohibido para los
agentes de claude (nunca las herramientas básicas sin argumentos, ni lo que
tus propios settings de claude permiten).
`--approved` y `--revoke` listan lo aprobado y lo retiran. Mientras un archivo de
settings de claude no se pueda leer, las tareas de claude esperan y la corrida
dice por qué. claude además lee
por su cuenta los settings del propio proyecto, y orch no puede impedir lo que
aplica de ellos. Sin sandbox, un agente que puede correr las herramientas del
proyecto corre código con tu usuario: las reglas no son un muro a su alrededor.
Un agente que puede editar archivos y correr los checks del proyecto puede
correr cualquier cosa que esos archivos digan; el sandbox es lo que limita eso. Los agentes de una ruta `acp` no usan estos permisos: orch permite cada pedido
una vez, incluido lo que rechazaste. Por eso, donde ya respondiste o decidiste algo
sobre un agente ACP, una
ejecución desatendida solo arranca un agente ACP después de
`orch approve acp <agente>`; sus tareas esperan hasta entonces. El chat no se
frena: te pregunta cada pedido. En
[CONFIG.md](CONFIG.md#approving-an-acp-agent) está lo que la aprobación no
cubre (un paquete fijado por versión, no por contenido).

Un proyecto nuevo trae `report_findings.enabled: false`: el wizard y
`orch start` lo preguntan una vez, con **no** por defecto, y dicen cómo
encenderlo (`orch init --report-findings`, o `report_findings.enabled: true` en
`.orchestrator/config.yaml`). Encendido, los agentes que encuentran un bug en el
propio orch **encolan** un reporte en la base de datos del proyecto: nada sale
de la máquina y nada se publica por su cuenta. Lees cada uno, con el título y el cuerpo tal como se publicarían
en Guria-Studio/orch con tu login de `gh`, con `orch findings` o en la página
System › Findings del dashboard, y lo envías (`orch findings send ID`) o lo
descartas. Enviar abre un issue público con tu login de `gh`, así que los
botones Enviar/Descartar del dashboard solo funcionan desde esta máquina;
abierto por un túnel o desde otro dispositivo en la red quedan deshabilitados
con ese comando como pista (`orch findings send ID`, o abre el dashboard en
`http://127.0.0.1:<port>`, por ejemplo con `ssh -L`). `orch run` y Now dicen
cuántos esperan. Mira
[`DOGFOODING.md`](DOGFOODING.md).

Un proyecto en blanco empieza con **una tarea de ejemplo**, `F0.T1` ("Add a
Getting started section to README.md"), en el modelo más barato de una CLI
instalada, para que el primer `orch run` muestre a un agente trabajando. Cada
tarea parte de un commit, así que primero haz commit de lo que escribió init;
init lo avisa cuando el repositorio no tiene ninguno:

```bash
git add -A && git commit -m "orch init"
orch run
```

Sin remote de git, el trabajo queda en la rama local `orch/<task-id>` de cada
tarea: sin push y sin pull request.

Un proyecto con template (`--template`) viene con tareas reales y ruteadas en
`tasks.json`: `orch tasks` funciona de inmediato, sin atomizar nada para probar
el resto de este manual.

---

## 3. Escribir specs y atomizarlos en tasks.json

Los specs son archivos markdown bajo `<project-root>/docs` (o donde apunte
`spec_root` en `config.yaml`) con el formato descrito en
[`SPEC-FORMAT.md`](SPEC-FORMAT.md). `orch atomize` los parsea y fusiona las
tareas nuevas en `tasks.json`, **en solo lectura salvo que pases `--apply`**:

```bash
$ orch atomize --help
Parse markdown specs and merge them into tasks.json (read-only unless --apply)

Usage:
  orch atomize [flags]

Flags:
      --apply               Escribí tasks.json (con backup). Sin este flag es read-only.
      --file string         Sólo un archivo markdown (bypass del walk de --specs-dir)
  -h, --help                help for atomize
      --list                Modo listar: sólo imprime lo parseado, sin merge/diff
      --no-backup           No crear backup .bak-<ts> al escribir (default: sí crea)
      --specs-dir string    Directorio de specs .md (default: <project-root>/<spec_root>, "specs")
      --tasks-json string   Path a tasks.json (default: <project-root>/tasks.json)
```

(El texto de ayuda de los flags está en español en el binario hoy: es la salida
real, no un error de este manual.)

```bash
# Vista previa: parsea cada spec del directorio de specs, muestra un diff, no escribe nada
orch atomize

# Un solo archivo
orch atomize --file specs/f1-auth.md

# Aplicar: escribe tasks.json (con un backup tasks.json.bak-<ts> salvo --no-backup)
orch atomize --file specs/f1-auth.md --apply
```

**Garantías**: es idempotente (volver a correrlo con el mismo spec no toca los
IDs de tareas existentes, solo agrega los nuevos); una tarea que nombra un
modelo que no está en `model_router.yaml` la detecta `orch validate` o el
despacho, no se acepta en silencio; el parser se salta los bloques de código
con fences de un spec (así un spec de ejemplo dentro de `specs/README.md` no se
importa como tareas reales).

**Las tareas nuevas quedan en `backlog`**, y `orch run` nunca despacha una
tarea en backlog. `--apply` termina diciéndolo, con el comando que las
promueve — `orch task set --id F1.1.T1 --status todo` para una, un bucle
`for id in …; do …; done` sobre el mismo comando para varias. Promueve las que
quieras correr. Si te olvidas, `orch run` (y `orch estimate`) dicen cuántas
tareas siguen en backlog e imprimen el mismo comando, en vez de solo "nothing
is ready".

---

## 4. Revisar el plan antes de correrlo

El comando `run` del binario en Go **no tiene flag `--dry-run`**: es una
carencia conocida y documentada respecto de Python (mira la fila de `run` en
[`CLI.md`](CLI.md)). Para ver qué haría una corrida, usa los comandos de solo
lectura:

```bash
# Todo lo que está mal en el DAG o el ruteo, antes de gastar un token
orch validate

# Qué está listo para despachar ahora mismo
orch tasks --status todo

# El grafo de dependencias, como Graphviz DOT
orch graph | dot -Tpng -o plan.png

# Qué despacharía la próxima corrida, y cuánto costaría y tardaría
orch estimate
```

`orch validate` corre los checks del preflight de Python que ya tienen un lugar
en Go: carga de config/router/tasks, schema, ciclos de dependencias y rutas de
modelo sin resolver. Exit code `0` si está limpio, `2` si encontró al menos un
error. También imprime consejos (`advice`) sobre el tamaño de las tareas y
las estimaciones que faltan. Los consejos no cambian el exit code.

```bash
$ orch validate --help
Static validation of tasks.json + routing (schema, deps, cycles, routes)

Usage:
  orch validate [flags]

Flags:
      --files   Also check that parent dirs of each task.files[] entry exist + are writable (not implemented yet)
  -h, --help    help for validate
      --json    Emit the full validation report as JSON on stdout
```

Corre también `orch doctor` aquí (mira [§13](#13-cuando-algo-falla)); cubre el
lado del entorno que `validate` no revisa: CLIs de proveedor realmente en el
`PATH`, estado del VCS, worktrees huérfanos, sensatez del preset de
presupuesto, salud de SQLite.

---

## 5. Run — despachar tareas a los agentes de IA

```bash
$ orch run --help
Walk the DAG, dispatching ready tasks to their CLI agents

Usage:
  orch run [flags]

Flags:
  -h, --help            help for run
      --max-tasks int   Start at most this many tasks (their retries do not count); 0 means no limit
      --mode string     auto dispatches everything ready; semi asks before each critical task (default "auto")
      --no-push         Skip pushing task branches — for a project with no remote
      --only string     Only dispatch tasks whose id matches this glob (dependencies still resolve across the whole DAG)
      --task-locks      Take a per-task lock, so several orch instances can share one project
      --worktree-mode   Give each task its own git worktree and branch (also settable as dispatch.worktree_mode)
```

```bash
# Despacha todo lo que esté listo, sin preguntar
orch run

# Pregunta antes de cada tarea marcada como crítica
orch run --mode semi

# Aísla cada tarea en su propio git worktree/rama y abre un PR por tarea
# si termina bien (necesita dispatch.worktree_mode / vcs.auto_pr — mira CONFIG.md)
orch run --worktree-mode

# Todavía no hay remote al que hacer push
orch run --no-push
```

**Ctrl-C** termina el trabajo en curso antes de salir, con exit code **130**.
Un **segundo** Ctrl-C manda SIGKILL de inmediato a todos los grupos de procesos
hijos.

**Modo worktree**: cada tarea recibe su propio git worktree y su rama, en
`<project>.worktrees/<task-id>/` junto al proyecto (mira `CONFIG.md`); si
termina bien, `orch` hace commit, push y, si `vcs.auto_pr` está activo, abre un
PR hacia `dispatch.base_branch`, y deja la tarea en `in-progress` para el
poller de CI. Un check de CI verde la marca `done` (y también la fusiona, si
`github.auto_merge` está activo: un merge rechazado porque la base acaba de
moverse se reintenta durante un par de minutos, y un PR atrasado respecto de su
base se actualiza primero, así las dependientes parten de una base que tiene el
código; un merge que nunca entra se informa con el error del propio gh en el
evento `pr_auto_merge_failed` y en la nota de la tarea); uno rojo vuelve a su
agente con los logs del fallo, una vez por defecto, y después pasa a `blocked`
— o, en una ruta pequeña, a una más fuerte (*Timeouts y CI en rojo*, en §9). Un rojo
causado por GitHub al no arrancar nunca el job (billing de Actions, el límite
de gasto) se bloquea de inmediato con esa razón, sin gastar el reintento. Un PR
que choca con su base se pone al día sobre el trabajo guardado de la tarea:
orch fusiona la base y hace push si la fusión es limpia, sin agente —
con `verify.enabled`, después de volver a correr los checks del verify local
sobre la fusión, así una fusión limpia que rompe un test vuelve al agente en
vez de llegar al PR; si no, el
agente recibe los archivos en conflicto y los commits de la base que los
causaron para resolverlos, `retry.conflict` veces (1 en un proyecto nuevo; una
config sin la clave sigue bloqueando como antes) antes de que la tarea se
bloquee nombrando los archivos. Una corrida que abre un PR termina antes de
consultar el CI de ese PR: una corrida que termina en verde se nota en el
*siguiente* `orch run`, igual que en Python.

**Cola de merge** (`merge_queue.enabled`, apagada por defecto, requiere
`github.auto_merge`): los PRs en verde se mergean de a uno — por fase y después
por cuántas tareas dependen de cada uno — y cada uno primero se pone al día con
`main` y, si eso lo cambió, se vuelve a verificar (checks y E2E, no la
revisión LLM) y se empuja, para que el CI corra sobre lo que de verdad se va a
mergear. Un conflicto, un re-verify que falla o un chequeo semántico en modo
bloqueo devuelve la tarea a su agente. Si la rama tiene la merge queue de
GitHub activa, orch le deja el orden. La cola se ve en la página CI del
dashboard. Ver `merge_queue` en `docs/CONFIG.md`.

**Qué tan bien predice el radar de conflictos** (`radar: warn`, el valor por
defecto): `orch radar report` cuenta, en los últimos 30 días (`--since 7d`,
`72h`, `all`), los avisos del radar (dos tareas que declaran los mismos
archivos, dos PRs abiertos que chocan) y los choques que pasaron de verdad (un
PR o un aterrizaje local en conflicto con la base, un merge limpio de la base
que rompió el verify local, un chequeo semántico que frenó un merge), y a
cuáles los precedió un aviso: acierto (choques predichos) y precisión (pares
avisados que sí chocaron), con cada choque y qué lo predijo; `--json` para
scripts.

**Choques que git no ve** (`semantic_checks`, #522): dos tareas que agregan
cada una la migración `005`, o registran cada una `GET /api/tests`, se mergean
limpio y rompen `main` juntas. Las reglas en `config.yaml` las atrapan —
`sequence` (nombres de archivo), `unique_key` (líneas agregadas) o `command`
(tu script) — al abrir el PR (aviso) y antes de que orch lo mergee o aterrice
(`mode: block` devuelve la tarea a su agente). `orch init` escribe la regla de
migraciones del stack que encuentra (Alembic, Django, Supabase, SQL numerado).
Ver `semantic_checks` en `docs/CONFIG.md`.

**Conocimiento del proyecto** (`knowledge.enabled`, activo en un proyecto
nuevo): lo que aprende una tarea llega a las que vienen después. Las lecciones
son archivos markdown cortos bajo `.orch/knowledge/`, que se commitean y se
revisan como cualquier otro archivo. Un agente registra una con la herramienta
MCP `orch_learn` (queda en su PR); orch redacta una cuando el verify local
rechazó un intento y el siguiente pasó, o cuando el agente resolvió un PR en
conflicto; tú agregas las tuyas con `orch knowledge add`. Cada prompt de
despacho lleva las pocas más relevantes bajo `Project knowledge`, primero las
cuyo `area` cubre los archivos de la tarea. `orch knowledge list` / `show` /
`rm` las administran y `orch knowledge stats` compara el éxito al primer
intento antes y después de la primera lección. Mira
[`CONFIG.md`](CONFIG.md#knowledge--new-451).

**Verify local con la app de la tarea** (`verify.app`): orch arranca la app en
el worktree de la tarea, con el `.env` de la tarea, antes de correr los tests
E2E, una vez por cada verify de cada tarea. Una app que migra su base de datos
al arrancar, inicia jobs programados o llama a proveedores reales lo hace cada
vez. Así que apúntala a una base de datos y a servicios que solo use esa tarea.
`dispatch.isolate_compose` aísla solo los contenedores dentro del proyecto
compose de la tarea, no una base de datos a la que el `.env` apunte fuera de
él. Mira [`CONFIG.md`](CONFIG.md#verify--new).

**Concurrencia, presupuestos y reintentos** se manejan con la config, no con
flags; mira [`CONFIG.md`](CONFIG.md).

**La ventana de presupuesto es por proyecto.** `budgets.yaml` cuenta los
dispatches de este proyecto, ponderados (lecturas de caché al 10%, escrituras
al 125%), contra un `token_budget` que tú calibras; no es la cuota de tu plan,
que comparten otros proyectos y tu propia terminal. claude y codex sí reportan
las ventanas reales del plan, de 5 horas y semanal — claude en su stream, codex
en el rollout de su sesión en `~/.codex/sessions/` (`$CODEX_HOME`), que orch lee
después de cada dispatch a codex — y la página Providers and quota del
dashboard y `orch report usage` las muestran. Escribe `source: provider` bajo un
proveedor en `budgets.yaml` (o `orch budget set codex --source provider`) para
pausar al `threshold_pct` de esas ventanas; mientras no haya un reporte vigente
decide la ventana de tokens. `orch budget show` dice, por proveedor, cuál decide.
El `budgets.yaml` de un proyecto nuevo ya controla así a claude y codex (85% en
el preset por defecto, `conservative`); un proveedor que llega a su límite se
anuncia una vez en la salida de `orch run`, con el comando `orch budget set`
que lo sube, y `orch status` muestra qué tareas esperan y hasta cuándo.

**Qué modelo corrió de verdad.** `codex exec` no lo dice; el rollout de su
sesión sí. orch guarda, por intento, el modelo y el esfuerzo con que corrió
codex (y `default` cuando codex descartó un service tier que el modelo no
ofrece) junto a los de la ruta: `orch status --json` lo muestra como
`effective`, la tabla agrega `(ran <modelo>)`, `orch metrics` cuenta los
intentos que corrieron otra cosa y cada uno escribe un evento `model_mismatch`
(`orch events <tarea>`). Lo que no se reportó queda desconocido.

### Empezar sin GitHub

Un repositorio que todavía no tiene remote —o cuyo remote no está en GitHub, o
una máquina donde `gh` falta o no tiene sesión iniciada— no necesita pull
requests para llevar el trabajo a la rama base. Pon `vcs.provider: local`
(`orch init` lo escribe por ti en esos casos; `orch start` también, una vez que
el repositorio tiene un commit). En todo caso init dice qué modo eligió: con un
remote en GitHub y `gh` con sesión iniciada en él, cada tarea terminada se sube
a su propia rama y abre un pull request; si no, se mergea aquí, e init dice por
qué y cómo cambiarlo (`gh auth login`; para GitLab, `vcs.provider: gitlab` con
glab con sesión iniciada):

```yaml
dispatch:
  worktree_mode: true
vcs:
  provider: local
```

Cada tarea sigue trabajando en su propia rama, en su propio worktree. Cuando
termina y pasa el verify local, orch **la fusiona con squash en
`dispatch.base_branch` aquí mismo**: un commit por tarea, con el título que
tendría el PR, y borra la rama. Las tareas se fusionan de una en una, y una
dependiente solo se despacha cuando sus dependencias ya están en la base, así
que parte de su trabajo. No se hace push y `gh` nunca se ejecuta. Una tarea
cuyo trabajo choca con la base recibe la base fusionada en su worktree y vuelve
a su agente para resolver el conflicto, `retry.conflict` veces; después se
bloquea nombrando los archivos (su trabajo queda en `orch/<task-id>`). Con el
verify local activo, una base que avanzó mientras la tarea trabajaba se
fusiona en su worktree antes del verify (y otra vez, repitiendo los checks, si
avanza durante él): lo que entra es lo que se verificó. Si la
rama base está en checkout con cambios sin commit en los mismos archivos, la
fusión se rechaza y la tarea se bloquea: haz commit o stash y luego
`orch task-status <id> todo`.

`orch status` muestra `merged_locally` como último evento de la tarea, el
dashboard dice "Fusionada localmente" donde iría el enlace al PR y el recibo de
la corrida lista las fusiones. `orch doctor` no pide remote ni `gh`.

**Pasar a GitHub más adelante**: crea el repositorio, `git remote add origin
<url>`, `git push -u origin main` y pon `vcs.provider: github` (y
`gh auth login`). A partir del siguiente `orch run`, cada tarea abre un PR como
siempre.

### Revisión, tests E2E y tus propios hooks

Las tres primeras son parte de la verificación local, el control que orch hace
del trabajo de una tarea antes de publicarlo. Necesita `verify.enabled: true`
(lo que escribe `orch init`) y `dispatch.worktree_mode: true`. Cada clave está
descrita en [`CONFIG.md`](CONFIG.md#verify--new).

#### Revisión con Open Code Review (opcional)

Cada tarea ya la revisa una IA distinta de la que la escribió. Si lo prefieres,
esa revisión puede hacerla [Open Code Review](https://github.com/alibaba/open-code-review),
un programa libre (`ocr`) que llama a un modelo de tu elección a través de
OpenRouter. Si no lo usas no pierdes nada.

**Qué sale de tu computadora.** Al proveedor (por defecto OpenRouter), con
**tu** clave, van:

- el cambio: tus archivos antes y después de la tarea;
- el título y la descripción de la tarea, su sección del spec, la lista de
  control de la revisión y las reglas de tu proyecto (las tres últimas como
  estaban antes de empezar la tarea, para que un cambio no escriba sus propias
  instrucciones; una ruta que tú escribiste y que sale del proyecto se lee de
  tu propia carpeta, como esté ahora);
- cualquier otro archivo del proyecto que el revisor decida abrir mientras lee,
  cambiado o no.

**Quedan fuera** de la copia con la que trabaja: los archivos de
`guard.protected_paths`, los `.env`, las claves privadas y archivos de
credenciales, `.gitignore`, `.gitattributes`, la carpeta `.opencodereview/` y
todo lo que git no sigue. Un cambio que parece llevar un secreto conocido, o que
toca un archivo protegido o con aspecto de secreto, no se envía a nadie, ni a
este ni a otro revisor, y la tarea queda marcada como no revisada.

OpenRouter lo cobra en tu cuenta, y ese dinero **no** entra en el gasto ni en
los presupuestos de orch. Ponle a la clave un límite de crédito en OpenRouter
antes de usarla.

**Para activarlo**, en este orden:

1. Instala `ocr` 1.15.1 o más nuevo. En la aplicación de escritorio, abre
   *Ajustes > Revisión y hooks* y pulsa *Configurar*: con Homebrew hay un botón
   *Instalar*; si no, un enlace a la página de descarga. A mano: `brew install
   open-code-review`, o un binario de la página de releases del proyecto.
2. Dale tu clave. La misma pantalla tiene *Configurar la clave*, que abre una
   terminal donde la escribes (orch nunca la ve), y *Probar la conexión*, que
   envía un mensaje corto y puede costar una fracción de centavo. A mano:

   ```sh
   mkdir -p -m 700 "$HOME/.orch/ocr"
   OCR_HOME="$HOME/.orch/ocr" ocr config provider
   ```

   Es una configuración de `ocr` que solo usa orch. No lee la clave que hayas
   puesto para tu propio uso de `ocr`.
3. Dile al proyecto que lo use. En esa misma pantalla pulsa *Usar en este
   proyecto*, escribe el *Modelo de OpenRouter* y pulsa *Guardar* (*Dejar de
   usarlo* lo deshace; ninguno de los dos aprueba nada). O edita
   `.orchestrator/config.yaml` del proyecto:

   ```yaml
   verify:
     reviewer: ocr
     review_model: deepseek/deepseek-v3.2   # un id de modelo de OpenRouter
   ```

4. Apruébalo: *Aprobar* en esa pantalla, o `orch approve ocr` en la carpeta del
   proyecto (escribe `yes`). Hasta entonces no se envía nada. La aprobación es
   tuya y solo para esa carpeta; otro modelo, proveedor u `origin` vuelve a
   pedirla. Para un proyecto en un servidor, ejecuta el comando allí.

**Qué hace con el resultado.** Los hallazgos críticos o altos devuelven la
tarea a su agente. El resto se muestra como menor. OCR no lee todos los
archivos (los de tests y los tipos que no conoce, por ejemplo): el dashboard y
la aplicación de escritorio dicen cuántos no leyó y los nombran. Cuando se salta
un archivo que alguien tiene que leer, como uno muy grande, otra IA revisa
también el cambio, y la pantalla dice cuál.

**Cuando no puede correr** (no está instalado, no está aprobado, no hay clave,
el servicio está caído, o el modelo es el mismo que escribió la tarea), revisa
otra IA instalada entre claude, gemini, codex y opencode, que no sea la que
escribió, y la tarea dice por qué OCR no corrió. **Eso gasta tu cuota con ese
proveedor en cada tarea** hasta que OCR vuelva a funcionar. Si nadie puede
revisar, la tarea no falla, pero queda marcada como no revisada.

`orch run` y `orch doctor` lo dicen antes de gastar nada, en inglés. Una corrida empieza con una de estas dos líneas:

```
note: Open Code Review will send this project's code to OpenRouter (model <id>).
note: Open Code Review is not approved for this project on this machine, so it is sent nothing: run `orch approve ocr`.
```

`orch doctor` avisa en `verify.reviewer` qué falta y cómo
arreglarlo: sin aprobar, `ocr is not installed`, otro programa llamado `ocr`,
versión vieja o `no key is set`. No comprueba que la clave funcione.

#### Tests de punta a punta

Un test de punta a punta (E2E) maneja tu aplicación terminada, como lo haría
una persona. Sin más configuración, cada tarea corre los comandos de
`verify.e2e`. Con `verify.e2e_smoke`, corren según el momento:

```yaml
verify:
  e2e_smoke: ["npx playwright test --grep @smoke"]   # unos pocos tests rápidos
  e2e: ["npx playwright test"]                       # la suite completa
  e2e_report: e2e-report.json                        # el informe JSON de Playwright
```

- Al cerrar un **paquete** (el `F1.2` de una tarea `F1.2.T3`): los tests smoke.
- Al cerrar una **fase**: la suite completa.
- El resto de las tareas: sin E2E.

Un paquete o una fase se cierra con una *tarea de cierre*, que depende de todas
las demás. `orch validate` avisa de cada una a la que le falta, y **mientras a
una fase le falte alguna, todas sus tareas siguen corriendo la suite `e2e`
completa**. Cuesta tiempo y, cuando un test falla, otro intento del agente.

Antes de que el código llegue a `main`, correr la suite completa es trabajo de
**la CI de tu proyecto**. orch no comprueba que esa CI exista ni que corra
tests E2E.

Si un comando no está instalado, orch lo salta con un aviso, y la tarea puede
pasar sin él: mira `orch doctor`. La página Tests del dashboard dice en cada
ejecución si fueron los flujos smoke o la suite completa.

**Cuando un agente cambia un test que acababa de fallar** (con `e2e_smoke`
definido), la tarea se detiene y te espera, porque un test editado para que pase no demuestra nada. El motivo
en la tarea nombra los archivos. Mira el cambio y después:

- **Aceptar** (en el dashboard, en la aplicación de escritorio o con `orch task
  accept --id ID`) si el cambio en el test está bien. No fusiona nada: la tarea
  vuelve a la cola, y el próximo `orch run` verifica el mismo trabajo sin
  correr ningún agente y lo publica si pasa. Tu sí vale solo para el contenido
  de esos archivos tal como lo viste, una vez.
- **Devolver** si está mal, con una nota que lo diga. El agente vuelve a
  trabajar. Si el test sigue cambiado, la tarea se detiene otra vez.

orch no lo ve todo: un archivo auxiliar fuera de tus carpetas de tests, o un
cambio en el script que ejecuta un comando, pasan inadvertidos. Sin
`e2e_report` tampoco sabe qué tests corrieron.

#### El juez: una segunda opinión (opcional)

Un modelo de decisión pequeño contesta sí o no sobre cada tarea terminada: si se cumplió cada criterio escrito, si se debilitó una prueba, si el cambio muestra lo que señala el revisor. Es **solo una opinión**: no aprueba, no bloquea, no devuelve nada y no reemplaza la revisión.

**Cuándo corre.** En cada intento, después de que pasan los comandos y las pruebas E2E de la verificación local, a la vez que la revisión y antes del push. No se le pregunta si antes falla una verificación.

**Encendelo** (app de escritorio, *Ajustes > Juez*; viene apagado, y la elección es tuya, por carpeta de proyecto):

1. En *Configuración del proyecto*, dejá encendidos **Verificar antes del push** (`verify.enabled`) y **Un worktree por tarea** (`dispatch.worktree_mode`); sin los dos el juez no corre nunca, y *Ajustes > Juez* dice cuál falta. El segundo cambia cómo trabaja orch: cada tarea corre en su propia carpeta y rama.
2. Elegí dónde usarlo: **OpenRouter** (pide tu clave de OpenRouter), **TypeSafe** (tu clave de TypeSafe), **Tu propio modelo** (la dirección de un servidor que hable el protocolo *System One*; un endpoint de chat común no sirve; clave opcional) o **9router** (su dirección, por defecto `http://localhost:20128`; clave opcional; necesita una versión que sirva `/v1/systemone`). La dirección es `https`, o `http` en `localhost`, en tu computadora o en una red privada por su IP (un nombre como `x.localhost` pide `https`).
3. Escribí un modelo o tocá una sugerencia, y poné la clave o la dirección. Cambiar una dirección borra su clave y sus aprobaciones.
4. Tocá **Probar con un ejemplo**. No envía nada de tu proyecto, y puede costar algo.
5. Encendé el interruptor, leé qué se va a enviar y tocá **Aprobar**.

**Qué se envía.** El título de la tarea, el cambio (entero, o la parte que entra) con los nombres de sus archivos, los criterios escritos de la tarea (la lista *Done when* o *Criterios de aceptación* de su sección de la spec o de su descripción) y el título y el archivo de cada hallazgo bloqueante. Va al servicio que elegiste: por OpenRouter también a la empresa del modelo, por 9router al proveedor que conectaste allí. Por defecto, para Jev cada pedido lleva unos 11.000 tokens (30.000 solo en TypeSafe), así que un cambio grande puede juzgarse solo en parte.

**Qué lo frena.** El interruptor apagado, o falta de aprobación para ese proyecto, dirección y modelo; falta de clave o de dirección cuando hace falta; un cambio que toca un archivo que parece secreto o de `guard.protected_paths`, o que contiene un secreto conocido (no se envía nada; la detección no atrapa todos los secretos); un modelo juez que escribió la tarea; un presupuesto `judge` pasado de su tope. Quedan afuera `.env*`, `.gitignore`, `.gitattributes`, `.opencodereview/` y los archivos con contenido binario.

**Costo.** Le pagás al servicio; mirá el precio en la página del modelo en OpenRouter o en la lista de modelos de TypeSafe (con 9router o tu servidor, lo que corra ahí). Un intento envía como máximo `max_requests` pedidos (4). Para bajarlo para vos, agregá `"limits": {"max_requests": 1}` en `~/.orch/judge.json`, sin tocar el resto. Usá una clave con un límite de gasto bajo. El gasto suma en el total de la tarea cuando el servicio informa el costo (TypeSafe no lo informa); una entrada `judge` en `budgets.yaml` le pone tope.

**Leé las respuestas** en la página de la tarea. *Revisar* es un criterio no cumplido o una prueba debilitada; *Bien* lo contrario; *Dato* un sí o no sobre lo que señala el revisor; *No sabe* junta "no está seguro" y "no visto". "Parcial" significa que vio solo una parte. Un aviso de texto dirigido a una IA significa: creele menos. *Revisar* también marca la tarjeta de la tarea. Ajustes dice cuántas veces coincidió con lo que pasó (revisión bloqueante, CI fallida o tu devolución), a partir de 20 tareas comparadas. Si casi nunca avisa de los problemas, marca trabajo que estaba bien o no lo leés, apagalo.

**Un proyecto en un servidor** se configura desde la misma pantalla. La clave, la elección y la aprobación son del usuario del servidor, en su `~/.orch`, y el servidor hace el pedido de prueba y los de la ejecución. Una clave va al servidor solo cuando la escribís ahí; clave y dirección sirven para todos los proyectos de ese usuario, y quienes comparten el usuario del servidor las comparten. *Máquina propia* y *9router* en `localhost` son los del servidor, no los de tu Mac. Con un orch más viejo en el servidor, Ajustes muestra los comandos de abajo.

**Terminal** (en un servidor: allí, en la carpeta del proyecto). `orch judge test` y `orch judge status` comprueban el resultado.

```sh
orch judge use openrouter          # también: typesafe, own, 9router; --model, --address
orch judge key openrouter          # se escribe sin verse
orch approve judge                 # escribí yes; --revoke la quita
orch judge off                     # o: on
```

**Límites conocidos.** Puede equivocarse, y un texto dentro del cambio puede influirlo. Una verificación repetida tras reiniciar orch vuelve a preguntar, y a pagar. Sin el sandbox (solo Linux), un agente que corre como vos podría leer el archivo con tus claves. El dashboard web y la página del cliente no muestran la opinión. Detalles: [`CONFIG.md`](CONFIG.md#verifyjudge--new).

#### Comentarios en líneas de un cambio

En la aplicación de escritorio, abre los cambios de una tarea, pulsa *Comentar
esta línea* en las líneas que quieras y después *Enviar comentarios*. La
**misma tarea** se reabre y su agente recibe tus comentarios en el próximo
`orch run`. También vale sobre trabajo ya fusionado:

- Sin fusionar todavía: el siguiente intento continúa sobre la rama de la tarea
  y su PR abierto. Aceptar espera a que ese trabajo se publique.
- Ya fusionado: el siguiente intento parte de la rama base y agrega un commit
  nuevo. Los tests smoke y el veredicto final del paquete eran sobre el código
  anterior: **devuelve tú su tarea de cierre**.

Un envío admite hasta 30 comentarios de 1000 caracteres. Una tarea en ejecución
no admite ninguno (detenla primero), y un comentario que contenga un secreto se
rechaza. La pestaña *Entrega* de la página *Calidad* muestra lo que entregó
cada paquete: hallazgos, E2E, costo y el veredicto del agente de cierre.

#### Tus propios hooks

Un hook ejecuta un comando tuyo cuando pasa algo, por ejemplo para avisarte de
que una tarea te necesita. Los hooks viven solo en **tu**
`~/.orch/hooks.yaml`; un proyecto no puede traer los suyos.

```yaml
hooks:
  - events: [needs_attention, run_ended]
    command: ["/usr/local/bin/my-notify", "--quiet"]
```

El comando lleva la ruta completa y corre sin shell. Los eventos son
`needs_attention`, `agent_cut`, `task_handed_over`, `server_down`,
`server_back` y `run_ended`.

Un hook nuevo o cambiado **no corre hasta que lo apruebes**: `orch approve
hooks` (escribe `yes`), o *Ajustes > Revisión y hooks* en la aplicación de
escritorio. Lee lo que muestra: el comando corre como tú, con tu entorno y sus
secretos. orch no le envía código, títulos ni notas, solo qué evento ocurrió y
sobre qué. Si no puede correr, `orch run` dice cuántos hooks esperan, y el
último resultado de cada uno se ve en esa pantalla y queda en
`~/.orch/hooks-status.json`. Un archivo de hooks que otros puedan escribir, o
que no se pueda leer como YAML válido, se ignora con un aviso. Ver
[`CONFIG.md`](CONFIG.md#hooksyaml).

Estas aprobaciones evitan accidentes y la configuración de un proyecto clonado.
No detienen a un agente hostil que corra con tu mismo usuario.

---

## 6. Abrir el dashboard

```bash
$ orch dashboard --help
Serve the operator dashboard on a local HTTP port.

Shows the project's state. From this machine the operator can also
act on it — edit and steer tasks, accept or send back their work,
change config, budgets and lessons — through the same functions as
the CLI commands; it never drives orch run. The
client profile (`stakeholder` in config) gates every data route
behind a token and an allow-list, so your client sees only the
client page — see `profile` and `token` under `dashboard:` in
config.yaml, which the flags below override.

Usage:
  orch dashboard [flags]

Flags:
  -h, --help             help for dashboard
      --host string      Address to bind; beyond localhost (0.0.0.0) every remote request needs the token (default "127.0.0.1")
      --port int         Port to listen on; 0 picks any free one (default 7420)
      --profile string   Access profile: operator, stakeholder or both (default: config.yaml)
      --token string     Shared token a client session must present (default: config.yaml)
      --tunnel           Also start the Cloudflare quick tunnel (needs tunnel.enabled and cloudflared), and stop it on exit

Global Flags:
      --config string         Path to config.yaml (default: .orchestrator/config.yaml)
      --project-id string     Project id override. Env fallback: ORCH_PROJECT_ID.
      --project-root string   Project root; default = cwd. Env fallback: ORCH_PROJECT_ROOT.
```

```bash
# Todo, para ti
orch dashboard

# Un proyecto sintético con historial realista, para recorrerlo primero
# (no despacha nada; los datos se borran al detenerlo)
orch dashboard --demo

# La última corrida terminada en Markdown, para pegar en un PR o un chat: tareas
# hechas y bloqueadas, tiempo real y de agentes, gasto por proveedor, PRs (--json para scripts)
orch report receipt

# La misma corrida en palabras simples: qué se construyó, por qué se detuvo cada
# tarea bloqueada y los próximos pasos con su comando (orch run lo imprime al terminar)
orch report summary

# Un enlace para darle a un cliente, por un túnel rápido de Cloudflare (necesita
# `tunnel: enabled: true` en config.yaml y cloudflared en el PATH — la
# página Share muestra cómo instalarlo). Imprime el enlace a la página del cliente,
# con el token que exige cada petición por el túnel; Ctrl+C lo revoca.
# La página Share también puede compartir por Tailscale (serve o Funnel).
orch dashboard --tunnel
```

El dashboard tiene cuatro destinos, más **System** (herramientas, proveedores
y cuota, skills, knowledge, findings, ajustes) aparte. **Now** es la primera
pantalla: la corrida, cada agente trabajando con su reloj en marcha, las tareas
bloqueadas y las que esperan una ventana de presupuesto (con el comando
que desbloquea cada una y, desde esta máquina, los botones que lo hacen), las fases y la
ventana de presupuesto; cuando una corrida termina, su recibo con la corrida en
palabras simples debajo: por qué se detuvo cada tarea bloqueada y los próximos
pasos con sus comandos. **Work** reúne List, Kanban, Graph, Phases y Pace como
pestañas que comparten un mismo conjunto de filtros en la URL; **Usage** reúne
tokens y gasto por modelo, tarea e intento, y el presupuesto; **Delivery** reúne
la página del cliente, el resumen para el cliente, CI, Tests
(cada corrida E2E que hizo el verify local, con lo que dejó un test que falló:
error, paso, captura, video, traza) y Share (un túnel rápido de Cloudflare o Tailscale). **Logs** se abre como
panel sobre cualquier página. Las direcciones antiguas (`/kanban`, `/budget`,
`/tunnel`…) redirigen a su nuevo lugar. **⌘K** (Ctrl+K) busca páginas, tareas
y filtros y copia comandos de la CLI; `g` y luego `n`/`w`/`c`/`d` cambia de
destino, `/` busca en la lista de tareas y `?` muestra todos los atajos. La
página de una tarea muestra su descripción como Markdown: código en línea, y
bloques con su lenguaje, colores de sintaxis y un botón para copiar (Editar
sigue mostrando el texto sin formato).

Su pestaña **Cambios** es la revisión: lo que cambió la rama `orch/<id>` de la
tarea respecto de su base (`git diff --merge-base`), como lista de archivos con
contadores +/− y hunks con colores de sintaxis; un archivo con más de 400
líneas cambiadas se abre plegado. Al lado, cada vez que el verify local devolvió
el trabajo, y los hallazgos de la revisión bajo el `archivo:línea` que nombran.
El operador local actúa desde ahí: **Aceptar** fusiona con squash el PR de la
tarea (`orch task accept`), **Devolver** reabre la tarea con tu nota para su
agente (`orch task note --retry`), **Bloquear** la detiene con la nota como
motivo. En modo local (`vcs.provider: local`) no hay PR: Aceptar hace commit de
lo que la tarea dejó en su worktree y fusiona con squash `orch/<id>` en la base
aquí, como hace la corrida, y luego marca la tarea como hecha; si el trabajo
choca con la base no cambia nada y el error nombra los archivos, para que la
devuelvas. Aceptar no fusiona nada mientras el agente de la tarea sigue corriendo,
ni nada de lo que no pueda dar cuenta: en modo
local, trabajo en el que el guard previo al PR encuentra algo puesto en
`block`; con una forja, una rama con commits que el PR no tiene, o un PR cuyo
head no se puede leer. La tarea queda hecha solo cuando el merge ocurrió, no
cuando apenas quedó en cola. Una sesión de cliente no ve la pestaña salvo que `api_task_diff`
esté en `dashboard.stakeholder_routes`.

Cuando un agente necesita una decisión que solo tú puedes tomar (una elección
de producto, dos specs que se contradicen), pregunta en vez de
adivinar: la herramienta MCP `orch_ask` bloquea su tarea con la pregunta y sus
opciones. El bloqueo llega a tus canales de notificación y el resumen del run
nombra `orch task answer --id ID`. Ese comando muestra la pregunta con las
opciones numeradas; respondes con `--option N` o con tus palabras, o desde la
página de la tarea, donde la pregunta aparece con un botón por opción. La tarea
vuelve a todo y su siguiente intento lee la pregunta y tu respuesta en
"Operator notes". Nunca lo uses para un secreto: preguntas y respuestas quedan
en las notas de la tarea y se envían al modelo, así que orch rechaza una que
parezca una clave o un token; pon el secreto donde el proyecto lo lee. El
cliente nunca ve la pregunta, solo que la tarea espera al equipo.

**Sistema › Conocimiento** lista las lecciones del proyecto (`.orch/knowledge/`)
con su área, origen, tarea y fecha, las filtra por área y origen y las busca
igual que la herramienta MCP `orch_knowledge_search`. Por lección muestra
cuántos prompts de despacho la llevaron y, de las tareas terminadas para las
que eran esos prompts, cuántas terminaron al primer intento: una lección que
ningún prompt usó, o cuyas tareas igual necesitaron reintentos, es candidata a
editar o borrar. El operador local agrega, edita y borra lecciones ahí con la
misma función que `orch knowledge add` / `rm`; cada cambio es un evento
`knowledge_edited`, y el commit del archivo lo haces tú. **Curar ahora** corre
`orch knowledge curate` (#452): un diálogo muestra qué haría la curación y
cuánto costaría, y **Confirmar** despacha su única tarea en segundo plano; la
página enlaza entonces esa tarea, que la corrida muestra como cualquier otra. Una curación a la vez. Una sesión de cliente nunca ve la página.

El dashboard está en inglés, español y portugués (Brasil). Arranca en el idioma
de tu navegador y, si no es uno de esos, en inglés; el botón de idioma al pie
de la barra lateral (o ⌘K → *Cambiar idioma*) lo cambia y este navegador
recuerda la elección. `dashboard.language` en `config.yaml` es otro ajuste:
elige lo que lee el **cliente** (página del cliente, resumen ejecutivo, PDF),
no las pantallas del operador. Comandos, flags y claves de config quedan en
inglés.

`--profile operator` (el valor por defecto) muestra todo: tareas, gasto por
modelo, logs. `--profile stakeholder` (el perfil del cliente; el nombre es un
alias de config) protege cada ruta de datos detrás del `--token` y de una
allow-list de rutas seguras para el cliente: sin líneas de log, sin prompts,
sin desglose de costo por modelo salvo que `dashboard.show_spend_to_stakeholder`
esté activo. Mira [`DASHBOARD-PROFILES.md`](DASHBOARD-PROFILES.md) para el
modelo de acceso completo y
[`DELIVERING-TO-STAKEHOLDERS.md`](DELIVERING-TO-STAKEHOLDERS.md) para el
recorrido de cara al cliente (resumen ejecutivo, timeline de fases, ETA,
bloqueos).

---

## 7. Inspeccionar una corrida: status, tasks, events, logs

```bash
# Resumen en una pantalla: tareas por status, gasto, últimos eventos, resumen de la corrida
orch status

# Todas las tareas con status/ruteo/dependencias, filtrable
orch tasks --status todo,in-progress
orch tasks --only 'F1.*'

# Historial de eventos de una tarea
orch events F1.1.T2 --tail 50

# El log crudo del agente para esa tarea
orch logs F1.1.T2 --tail 200
```

Los cuatro aceptan `--json` (salvo `logs`, que tampoco lo tuvo nunca en Python)
para scripts, y comparten los flags de proyecto
(`--project-root`/`--project-id`/`--config`).

Para seguir una corrida en vez de sacar fotos, `orch tui` mantiene esa misma
vista en vivo en la terminal: la tabla de tareas con el tiempo transcurrido de
cada una, el avance por fase, el gasto por proveedor y el log de la tarea
seleccionada como pasos. `↑`/`↓` (o `j`/`k`) eligen una tarea, `f` rota el
filtro de status, `q` sale. Solo lee, así que corre junto a `orch run` en otra
terminal.

```bash
$ orch status --help
The quick check: task counts, costs, last events, run summary (--json for scripts)

Flags:
  -h, --help            help for status
      --json            Emit the raw snapshot as JSON
      --only string     Restrict task rows to ids matching this glob
      --status string   Comma-separated status filter (e.g. todo,in-progress)
```

---

## 8. Arreglar cosas a mano: task set, task-status, reset

```bash
# Cambiar el status de una tarea directamente (las transiciones ilegales salen con exit 3)
orch task-status F1.1.T5 todo --note "re-queued after manual fix"

# Lo mismo, con la superficie más nueva `task set`. No hay flag de milestone:
# un milestone es una fase, y la fase de una tarea vive en tasks.json
orch task set --id F1.1.T5 --status todo

# Rutear una tarea a otro modelo: una clave de model_router.yaml, escrita en tasks.json
orch task set --id F1.1.T5 --model codex/gpt-5.4

# Ver qué tareas in-progress parecen atascadas, sin tocar nada
orch reset

# Devolverlas de verdad a todo
orch reset --requeue --only 'F1.*'
```

```bash
$ orch task set --help
Set a task's status, or its model

Flags:
  -h, --help            help for set
      --id string       Task ID, e.g. F1.1.T3
      --model string    Set the task's model in tasks.json: a model_router.yaml key, which names the backend
      --status string   Set the task status (e.g. done, in-progress, blocked)
```

`reset` lee el status **real** de runtime desde el backend de estado, no el
campo `status` propio de `tasks.json` (que puede estar desactualizado): una
diferencia deliberada respecto de Python, documentada en [`CLI.md`](CLI.md).

---

## 9. El router de modelos

`model_router.yaml` asocia el modelo declarado de una tarea a una CLI de
backend, su nombre `cli_model` y un tier de costo.

**Usar varias IAs.** El `"model"` de una tarea en `tasks.json` es una clave de
`model_router.yaml`, y esa entrada nombra la CLI que la corre. Tres tareas,
tres CLIs:

```json
"tasks": [
  { "id": "T1", "model": "claude/sonnet", ... },
  { "id": "T2", "model": "codex/gpt-5.4", ... },
  { "id": "T3", "model": "gemini/gemini-2.5-flash", ... }
]
```

```yaml
# .orchestrator/model_router.yaml — orch init already writes these entries
claude/sonnet:
  backend: claude
  cli_model: sonnet
  tier: standard
  is_premium: false
codex/gpt-5.4:
  backend: codex
  cli_model: gpt-5.4
  tier: standard
  is_premium: false
gemini/gemini-2.5-flash:
  backend: gemini
  cli_model: gemini-2.5-flash
  tier: cheap
  is_premium: false
```

`orch router validate` comprueba que cada tarea resuelva a una entrada, y
`orch doctor`, que cada CLI que nombran esas entradas esté instalada.

**Esfuerzo de razonamiento.** El `effort:` de una ruta fija cuánto piensa su
CLI. `low`, `medium` y `high` valen en todos los backends (codex, agy y muse
los pasan). Las rutas de codex aceptan además los niveles superiores —
`xhigh`, `max`, `ultra`— que el catálogo de modelos de codex
(`~/.codex/models_cache.json`, que escribe el propio codex) lista para ese
modelo; sin el catálogo, o con un nivel que el modelo no lista, `orch
validate` falla y nombra los niveles que ese modelo acepta. La matriz
completa está en `docs/CONFIG.md`.

```yaml
codex/gpt-6-astra:
  backend: codex
  cli_model: gpt-6-astra
  tier: premium
  effort: xhigh
```

**Failover cuando un proveedor se queda sin cuota.** Por defecto, una tarea con
rate limit espera `retry.rate_limit` y vuelve a intentar con la misma CLI. Dale
a su ruta una lista `failover:` de otras claves de ruta y el reintento va de
inmediato a la primera cuyo proveedor todavía tenga cuota, en el mismo
worktree, así el trabajo hecho se conserva. También cuenta el aviso de claude
de que su ventana se agotó. orch recuerda el proveedor agotado hasta su reset
(la hora que indica claude, o si no el backoff de rate limit), y las tareas
siguientes de esa ruta en la corrida van directo al failover. El gasto, los
eventos y el dashboard muestran el backend que corrió de verdad. Una clave que
no es una ruta hace fallar `orch validate`.

```yaml
claude/sonnet:
  backend: claude
  cli_model: sonnet
  tier: standard
  failover: [codex/gpt-5.4, gemini/gemini-2.5-flash]
```

**Tareas pequeñas.** Una ruta con `task_size: small` es para tareas pequeñas.
Sirve para un modelo que lleva a cabo una tarea bien definida y no planifica,
como uno de pesos abiertos. En esa ruta, `orch validate` imprime consejos por cada tarea
que nombra más de 3 archivos o tiene una estimación de más de 1 h, y la tarea
corre igual. El prompt de una tarea pequeña lleva su sección del spec completa,
hasta 8.000 caracteres, y le dice al agente que no abra el archivo. Una sección
más larga queda en su archivo, y al agente se le dice que lea solo esa
sección. La CLI arranca con las skills apagadas donde puede: pi, codex,
opencode y claude apagan todas; muse apaga solo las que toma de otras CLI;
gemini, agy y acp no tienen un interruptor que orch pueda usar. Una tarea que
necesita una skill del proyecto va en una ruta sin `task_size`. La tabla
completa está en [`CONFIG.md`](CONFIG.md#model_routeryaml--the-routes).

```yaml
pi/qwen:
  backend: pi
  cli_model: ollama/qwen3-coder   # uno que muestra `pi --list-models`
  tier: cheap
  task_size: small
```

**Cuando el servidor del modelo está apagado.** Un servidor que no responde no
es una falla de la tarea. `orch run` le pregunta antes de despachar; mientras no
responde, las tareas de sus rutas esperan, no gastan intentos y no se pasan a
otra ruta, las demás rutas siguen, y te llega una notificación. Cuando vuelve a
responder se despachan, con otra notificación. Un intento que muere por culpa
del servidor tampoco cuenta contra la tarea. Tú enciendes el servidor, o
corriges su clave; en orch no hay nada que hacer. La dirección es el `server:`
de la ruta; una ruta `pi` sin él la toma del `models.json` de pi, y orch lee ahí
la dirección, nunca la clave. `server: none` apaga la comprobación.

**Cuando un modelo pequeño no puede con su tarea.** Tiene dos pruebas (una
verificación local que falla o un intento fallido), y después la tarea pasa a
una ruta más fuerte. Un timeout la pasa de inmediato; un límite de uso o un
error de permisos no. El destino es el `escalation_model` de la ruta, si no
`supervision.handover_to`, si no una ruta de Claude Sonnet, si no una de Codex.
Sin ninguna de ellas la tarea queda bloqueada, y el mensaje dice cuál de las dos
claves configurar. El siguiente agente trabaja sobre lo que dejó el anterior. La
tarea se queda en su ruta nueva, incluso después de reiniciar o de devolverla a
`todo`. Una corrida traspasa como máximo 3 tareas (`supervision.max_handovers`;
0 es sin tope): la siguiente queda bloqueada, no empieza nada más, los agentes
en marcha terminan, la corrida acaba `stuck` y te avisa. Un `orch run` nuevo
cuenta desde cero.

```yaml
# config.yaml
supervision:
  handover_to: [claude/sonnet, codex/gpt-5.4]
```

**Devolver una tarea a su ruta.** Edita su modelo, con la clave de la ruta
pequeña aunque `tasks.json` todavía la nombre:

```bash
orch task edit --id F1.T3 --model pi/qwen
```

**Un agente atascado.** Un agente está atascado cuando no da señales de vida
durante `watch.stall_after_s` (10 minutos por defecto), o está en bucle: hace la
misma llamada 5 veces sin que cambie ningún archivo de su worktree entre ellas.
Correr los tests, editar y volver a correrlos no es un bucle.

- En una ruta pequeña orch detiene a ese agente y traspasa la tarea,
  conservando su trabajo. Tu webhook recibe `task F1.T3 goes from pi/qwen to
  claude/sonnet: it went silent after 12m0s` (o `it was repeating the same
  call`) en vez de "looks stuck", y `orch events F1.T3` muestra `cut by orch: …`
  con lo que estaba haciendo el agente.
- orch no detiene a un agente antes de que su modelo haya escrito algo, ni por
  silencio con `watch.liveness: false`. En una ruta con `server` propio (un
  modelo local calcula allí, así que el agente parece parado) espera el doble de
  `stall_after_s`. En ambos casos el timeout igual termina el intento.
- Un agente cuyo comando solo espera (ssh, un contenedor, un trabajo remoto, una
  descarga fuera de su worktree) parece en silencio y se corta: en un proyecto
  así, sube `watch.stall_after_s` o apaga `cut_stuck_small`.
- La tarea queda bloqueada, diciendo por qué, cuando no hay ruta a la que
  pasarla, cuando se llegó al límite de traspasos, o cuando su trabajo no se
  puede commitear (el agente dejó a medias un merge suyo; el worktree se
  conserva).
- Una tarea marcada como hecha o bloqueada mientras corría el agente se queda así,
  y una cuyo servidor de modelos está apagado lo espera.
- En cualquier otra ruta orch solo te avisa. Para que en las pequeñas también
  solo avise, pon `supervision.cut_stuck_small: false`; con
  `watch.enabled: false` orch ni avisa ni detiene.

**Timeouts y CI en rojo.** Un timeout no se reintenta salvo que escribas
`retry.timeout.max_attempts` (el primer despacho cuenta).

- Un PR con el CI en rojo vuelve a su agente con los logs del fallo, una vez por
  defecto. `retry.ci_failed.max_attempts` dice cuántas veces; sin escribirlo lo
  dice `vcs.ci_max_retries`. Con `ci_failed.max_attempts: 0` no se devuelve
  nada, mientras que `ci_max_retries: 0` sigue siendo una vez.
- Si después sigue en rojo, la tarea queda bloqueada. En una ruta pequeña en vez
  de eso se traspasa, sobre el mismo PR y con los logs del CI, y la ruta más
  fuerte tiene la misma cantidad de intentos. Con límite 0 queda bloqueada, sin
  traspaso.
- Un PR que choca con su base no es motivo de traspaso: la tarea sigue en su
  ruta.
- Un PR en rojo o en conflicto que no puede volver a su agente queda bloqueado,
  así no deja la corrida abierta.

**Esperar en vez de mirar.** `orch wait` vuelve cuando algo necesita tu atención
o termina la corrida, así un script o un agente de chat no tiene que consultar
cada tanto:

```bash
orch run > run.log 2>&1 &
orch wait --json
```

Sale con `0` cuando la corrida terminó y no queda nada por hacer, `3` cuando
algo necesita atención (una pregunta, una tarea bloqueada, un servidor apagado,
un agente atascado), `4` cuando la corrida terminó de otra forma y `5` cuando
pasó `--timeout`. Para volver a esperar, pasa el `at` del último resultado como
`--since`, o vuelve al instante con el mismo ítem. Todas las opciones y los
códigos de salida están en [`CLI.md`](CLI.md).

```bash
# ¿Cada task.model resuelve a una entrada del router?
orch router validate

# Agregar entradas inferidas para lo que no esté ruteado, en un tier dado
orch router add-missing --tier standard
orch router add-missing --yes   # sin la pregunta de confirmación
```

```bash
$ orch router --help
Inspect and maintain model_router.yaml

Available Commands:
  add-missing Append inferred model_router.yaml entries for every unrouted task model
  validate    Check that every task.model resolves to a model_router.yaml entry
```

`add-missing` muestra el plan y pregunta `y/N` antes de escribir, igual que
Python; `--yes` es como un script evita la pregunta (nunca por detección de
TTY: una corrida desatendida con `--mode auto` no debe quedarse pausada en
silencio esperando stdin).

---

## 10. Inspeccionar la config

```bash
orch config show
```

Imprime la config efectiva (los valores por defecto fusionados con
`config.yaml` y cualquier override), seguida de dónde salió cada valor, y las
claves de tu `config.yaml` que orch no reconoce (una buena forma de detectar
una clave mal escrita que en silencio no hace nada). Referencia completa de
claves: [`CONFIG.md`](CONFIG.md).

```bash
$ orch config --help
Config helpers

Available Commands:
  show        Print the effective config, merged with defaults, and where each value came from
```

---

## 11. MCP — que un agente maneje orch directamente

```bash
$ orch mcp --help
Serve orch's state to an MCP-capable agent over stdio.

Its tools read the project's tasks, run, budget, events and lessons;
report a task done or blocked, or ask the operator; and steer a task
on the operator's behalf. docs/MCP.md lists each one.

Speaks JSON-RPC on stdin/stdout; run it from an MCP client, not
from a terminal. See docs/MCP.md.
```

`orch init` ya escribió un `.mcp.json` que apunta a `orch mcp`: un agente
compatible con MCP (Claude Code incluido) lo toma automáticamente desde la raíz
del proyecto. No hay equivalente en Python; mira [`MCP.md`](MCP.md) para la
lista completa de herramientas y la forma del error de transición ilegal
(nombra cada status al que la tarea puede pasar legalmente, ya que quien llama
es un modelo que puede reintentar).

---

## 12. Instalar los skills de orch

```bash
$ orch install-skills --help
Install orch's skills (the orch manual, the planning pipeline, TDD, E2E) into claude, codex, opencode or cursor

Flags:
      --all              Install every embedded skill (default when --skill is omitted)
      --dry-run          Show what would be installed without writing anything
      --force            Overwrite an already-installed skill of the same name
  -h, --help             help for install-skills
      --path string      Claude target install directory (default: ~/.claude/skills)
      --skill strings    Install only this skill (repeatable); default is --all
      --target strings   Agent(s) to install into: claude, codex, opencode, cursor (repeatable) (default [claude])
```

```bash
orch install-skills                          # en ~/.claude/skills, --all
orch install-skills --target codex --target opencode
orch install-skills --dry-run                # vista previa primero
```

`--target claude` escribe directorios de skills reales bajo `~/.claude/skills`.
`--target codex` escribe los mismos directorios en la carpeta de skills de
codex, `$CODEX_HOME/skills` (`~/.codex/skills` si `CODEX_HOME` no está
definido), que codex descubre solo. `opencode` recibe en su lugar una sección
claramente delimitada, que se puede reemplazar de forma idempotente, al final
del `AGENTS.md` del proyecto; `cursor` recibe un archivo
`.cursor/rules/<name>.mdc`. Nueve skills vienen embebidos en el binario:
`orch-tdd`, cómo un agente trabaja una tarea con los tests primero (rojo,
verde, limpiar); `orch-e2e`, cómo un agente recorre una app en marcha en un
navegador y deja specs de Playwright; `orch`, el manual de operación para un
agente que trabaja dentro de un proyecto, y el pipeline de planificación:
`orch-plan` corre `orch-prd` (idea → `docs/prd/`), `orch-arch`
(→ `docs/arch/`), `orch-spec` (→ `specs/`, en el formato exacto que parsea
`orch atomize`) y `orch-tasks` (→ `tasks.json` con
`orch atomize --apply`), y se detiene para ti después de cada documento y antes
de aplicar nada. En un repositorio que ya tiene código, `orch-plan` corre antes
`orch-discover` (→ `docs/arch/000-discovery.md`): qué es el código, cada
afirmación citando su archivo, con los secretos versionados, los efectos
secundarios al arrancar y las preguntas para el cliente, y después propone
`gate.critical_paths`, `guard.protected_paths`, reglas y `verify.commands`, y
aplica solo los que confirmes. La página Sistema › Skills del dashboard tiene
una pestaña **Cómo funciona** que recorre estos pasos (cada skill, qué lee y
qué escribe, el comando que lo inicia) y marca los que ninguna CLI tiene
instalados todavía.

---

## 13. Cuando algo falla

### Corre `orch doctor` primero

```bash
$ orch doctor --help
Environment preflight — provider CLIs, VCS, worktrees, budget config, SQLite

Flags:
  -h, --help   help for doctor
      --json   Emit the full doctor report as JSON on stdout
```

```bash
orch doctor
```

Comprueba: que las CLIs de proveedor referenciadas por
`tasks.json`+`model_router.yaml` estén realmente en el `PATH`, que el ruteo esté
completo, la sensatez del preset de presupuesto, worktrees de git huérfanos, el
estado del VCS (repo/remote/auth), si existe `.mcp.json` y la salud de SQLite.
Misma convención de exit code que `validate`: `0` limpio, `1` solo warnings,
`2` al menos un error.

El login de cada CLI se comprueba donde la CLI puede decirlo gratis:
`claude auth status`, `codex login status` y `opencode auth list` leen las
credenciales locales (sin gastar tokens ni llamar a un modelo), y sin login es
un error que nombra el comando para entrar. gemini, agy, muse y pi no tienen ese
comando: su línea `backend.<cli>.auth` es un `skip` que dice que el login no se
comprobó y cómo comprobarlo a mano — hazlo antes del primer `orch run`.

También es un **informe de preparación**, en cinco secciones — Config (config,
router, tasks.json, modelos), Backends, Tasks, Permissions, Environment — y
termina con un veredicto: ``Ready to `orch run`.`` o lo primero que lo impide.
Tasks dice qué tareas despacharía `orch run` ahora y lista las tareas en
`backlog` cuyas dependencias están terminadas, con `orch task-status <id> todo`
para cada una. Permissions tiene un check `<cli>.permissions` por cada CLI que
usa el proyecto: si su agente puede reportar una tarea terminada (las reglas de
claude y de agy, el permiso `--add-dir` de codex sobre el directorio de
estado). `orch doctor --json` incluye la `section` de cada check y el
`verdict`.

### Tarea bloqueada

1. `orch logs <task-id> --tail 100`: lee la salida del propio agente
2. `orch events <task-id>`: mira lo que registró el propio orch (dispatch,
   fail, retry, budget_pause…)
3. Arregla el spec o el código a mano
4. `orch task-status <task-id> todo --note "..."` para volver a ponerla en cola
5. `orch run` de nuevo: solo toma tareas en `todo`

### `orch` no arranca — exit 1, error de estructura del proyecto

Falta `tasks.json` o `.orchestrator/config.yaml`, o no se puede leer.
`orch init --force` si de verdad debe ser un proyecto real, o revisa las
entradas `config.parse`/`router.parse` de `orch doctor --json` para ver el
error de parseo.

### `orch validate` / `orch doctor` salen con exit 2

Hay al menos un hallazgo con severidad de error: lee la salida legible (o
`--json`) para ver qué check falló y por qué; ambos comandos imprimen todos los
checks que corrieron, no solo los que fallaron.

### Una transición de status ilegal — exit 3

`task-status`/`task set --status` rechazan una transición que la máquina de
estados no permite (p. ej., `done` → `todo` directamente). El error nombra el
status actual de la tarea.

---

## 14. Actualizar orch

```bash
# Vuelve a correr el instalador: siempre trae el último release v* (sin -py)
curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh

# o: orch upgrade

# Verifica
orch --version
```

Los dos le preguntan a GitHub cuál es el último release, y GitHub permite 60
consultas por hora sin cuenta, contadas por conexión a internet: las comparten
todas las máquinas de tu red. Cuando se agotan, `orch upgrade` dice a qué hora se
renueva el límite. Con una versión indicada no se consulta:

```bash
curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh -s -- vX.Y.Z   # una versión de la página de Releases
```

Una copia instalada por la app de escritorio (en `~/.orch/bin/`) la actualiza la
app, no `orch upgrade`: actualiza la app en tu computadora y después conéctate a
esa máquina desde ella.

**La app de Mac se actualiza sola.** Cerca de una vez al día busca un release
nuevo. Descarga la versión más nueva en segundo plano, la comprueba y la instala
cuando sales de la app. Cerrar la ventana no es salir. Cerrar la sesión,
reiniciar o apagar el Mac no instala nada: la actualización espera a la próxima
vez que salgas. La app tiene que estar en una carpeta que tu usuario pueda
modificar, como Aplicaciones, y no ejecutarse desde la imagen de disco. Para
desactivarlo, usa *Ajustes > General > Actualizaciones > Descargar
actualizaciones automáticamente*: entonces no se descarga ni se instala nada
hasta que lo pidas. *Buscar actualizaciones*, en el mismo lugar, desactiva
también la búsqueda. La v0.42.0 es la última versión que instalas a mano:
descarga su DMG de la página de Releases y arrastra orch a Aplicaciones.

Actualizar el binario nunca toca el `.orchestrator/config.yaml`,
`model_router.yaml` ni `budgets.yaml` propios de un proyecto. Si quieres llevar
un valor por defecto nuevo a un proyecto existente, corre `orch init --force`
ahí y revisa el diff antes de hacer commit (sobrescribe los ajustes propios del
proyecto, así que no lo hagas a ciegas).

---

## 15. Funciones por capa

Cada comando de orch, agrupado por quién lo necesita y para qué. El núcleo es
el camino que recorre este manual; las otras capas están para cuando las
necesites, y ninguna hace falta para empezar. [`CLI.md`](CLI.md) tiene todos
los flags.

**Núcleo — agentes como equipo, una página para tu cliente**

| Comando | Para qué sirve |
|---|---|
| `orch start "idea"` | El primer comando: configura el proyecto, planifica la idea con claude o codex, la estima y corre las primeras tareas ([§2](#2-crear-un-proyecto-nuevo)). |
| `orch run` | Despacha cada tarea lista a su agente en paralelo, cada una en su worktree y su PR, revisada antes del push y con el CI vigilado ([§5](#5-run--despachar-tareas-a-los-agentes-de-ia)). |
| `orch dashboard` | Tu pantalla: los agentes trabajando, lo que te necesita, el diff de cada tarea para aceptarlo o devolverlo, y el botón Share para un enlace en vivo para el cliente ([§6](#6-abrir-el-dashboard)). |
| `orch publish` | Escribe la página del cliente como sitio estático, en una carpeta o una rama `gh-pages` (`--watch` la mantiene al día). |
| La página del cliente | Lo que abre tu cliente: avance por fase, bloqueos en palabras simples, la fecha estimada de entrega. En vivo detrás de un token, o publicada. |

**Agencias — varios clientes a la vez**

| Comando | Para qué sirve |
|---|---|
| `orch dashboard --portfolio "$HOME/clients/*"` | Todos los proyectos de tus clientes en un solo dashboard, para ver cuál te necesita sin cambiar de carpeta. |
| `orch cloud setup` + `orch publish --to cloud` | Aloja la página de cada cliente en un Cloudflare Worker de tu propia cuenta, con un enlace estable que funciona con tu máquina apagada ([`CLOUD.md`](CLOUD.md)). |
| `orch report pdf` | La página del cliente como un PDF A4 de una página, para adjuntar a un correo o una factura. |
| `orch notify digest` | El resumen ejecutivo y el avance de cada fase, impreso o enviado a Slack/Discord (`--send`); ponlo en cron para un informe semanal. |
| `presentation.branding` | El nombre, el logo y el color de tu agencia en la página del cliente y el PDF en lugar de los de orch ([`CONFIG.md`](CONFIG.md)). |

**Integraciones — las herramientas que tu cliente ya usa**

| Comando | Para qué sirve |
|---|---|
| `orch sync issues` | Convierte los issues de GitHub etiquetados del cliente en tareas (`gh-<número>`), y en cada corrida agrega solo lo nuevo. |
| `orch atomize --from-issues label:orch --model M` | Convierte cada issue abierto de GitHub que coincide con la búsqueda en un spec (`specs/issue-<n>-<slug>.md`) y sus tareas; muestra la vista previa y con `--apply` escribe. Una segunda corrida no importa nada dos veces. El PR de la tarea cierra el issue al mergear (`Closes`); con `vcs.provider: local` orch lo cierra con un comentario cuando aterriza su última tarea. |
| `orch atomize --from spec-kit --model M` (o `--from openspec`) | Convierte el `specs/<feature>/tasks.md` de cada feature de spec-kit (o el `openspec/changes/<change>/tasks.md` de cada change de OpenSpec) en un spec, `specs/speckit-<feature>.md` / `specs/openspec-<change>.md`, y sus tareas: las fases, los grupos `[P]` y los `depends on` pasan a dependencias, y las tareas marcadas quedan fuera. Muestra la vista previa y con `--apply` escribe; una segunda corrida con el `tasks.md` igual no cambia nada ([`SPEC-IMPORT.md`](SPEC-IMPORT.md)). |
| `orch export clickup` | Refleja el plan en una Folder de ClickUp para un cliente que sigue el trabajo ahí; al volver a correrlo, los estados se actualizan. |
| `orch export multica` | Crea el plan como issues de Multica, un padre por fase. |
| `orch ci setup` / `ci review` / `ci usage` | Escribe el pipeline de CI que pide el repositorio, corre una revisión con IA de cada PR dentro del CI y suma los minutos de Actions facturados. |
| `orch mcp` | Deja que un agente compatible con MCP lea y mueva las tareas de orch como herramientas ([§11](#11-mcp--que-un-agente-maneje-orch-directamente)). |

**Avanzado — ajuste y reparación**

| Comando | Para qué sirve |
|---|---|
| `orch bench` | Corre el mismo proyecto con cada proveedor y compara tareas terminadas, tiempo y gasto (agentes reales, con tope en `--max-usd`). |
| `orch router suggest` / `router refresh` | Qué ruta funcionó para qué tipo de tarea, con sugerencias más baratas o más fuertes; rutas para los modelos que ganaron tus CLIs ([§9](#9-el-router-de-modelos)). |
| `orch knowledge curate` / `knowledge stats` | Une y poda las lecciones que escribieron los agentes, como un PR; mide el éxito al primer intento antes y desde la primera lección. |
| `orch provider disable` / `enable` | Pausa un proveedor mientras falla; sus tareas esperan en vez de fallar. |
| `orch budget set` | Cambia el presupuesto de tokens, la ventana, el umbral o la fuente (`tokens` / `provider`) de un proveedor sin editar YAML. |
| `orch budget show` | La ventana de cada proveedor, qué la decide (los tokens de este proyecto o la cuota reportada del plan) y cuándo se reinicia. |
| `orch task salvage` | Acepta el trabajo que un intento anterior commiteó pero nunca publicó, sin volver a correr el agente. |
| `orch reset` | Encuentra tareas atascadas en progreso tras una caída, y las vuelve a encolar con `--requeue` ([§8](#8-arreglar-cosas-a-mano-task-set-task-status-reset)). |
| `orch dashboard token` | Rota o inspecciona el token que necesita un enlace de cliente. |
| `orch config show` / `set` / `unset` | La config efectiva y de dónde sale cada valor; edita claves conservando los comentarios del archivo ([§10](#10-inspeccionar-la-config)). |
| `orch findings` | La cola de reportes de bugs que los agentes escribieron sobre el propio orch; lee cada uno y envíalo o descártalo. |
| `orch upgrade` | Instala la última versión sobre este binario, verificada con checksum ([§14](#14-actualizar-orch)). |
| `orch claude-permissions` / `agy-permissions` | Agrega las reglas que esas CLIs necesitan para que sus agentes puedan reportar una tarea como terminada; la de claude, también las de los programas que corren los checks del proyecto. |

---

## Python legacy

El `orch` anterior a la reescritura (el dashboard en FastAPI,
`pipx install orch`, toda la historia de sprints que este binario en Go está
reemplazando funcionalidad por funcionalidad) está congelado en la rama
`python-legacy`, con el tag **`v0.11.0-py`**. Todavía se instala y corre
exactamente como lo documenta el manual propio de ese tag:

```bash
git checkout v0.11.0-py
pipx install .
```

o

```bash
pipx install git+https://github.com/Guria-Studio/orch.git@v0.11.0-py
```

Esa línea no recibe funcionalidades nuevas; solo avanza el binario en Go. Mira
[`RELEASING.md`](RELEASING.md) para saber por qué las dos líneas comparten un
mismo espacio de tags, separadas por un sufijo `-py` en vez de un prefijo de
rama aparte.

---

## Referencias

- Referencia completa de flags de la CLI, notas de paridad con Python: [`CLI.md`](CLI.md)
- Claves de config: [`CONFIG.md`](CONFIG.md)
- Formato markdown de los specs: [`SPEC-FORMAT.md`](SPEC-FORMAT.md)
- Servidor y herramientas MCP: [`MCP.md`](MCP.md)
- Modelo de acceso del dashboard: [`DASHBOARD-PROFILES.md`](DASHBOARD-PROFILES.md)
- Compartir la página del cliente: [`DELIVERING-TO-STAKEHOLDERS.md`](DELIVERING-TO-STAKEHOLDERS.md)
- Proceso de release y esquema de tags: [`RELEASING.md`](RELEASING.md)

## Feedback

Este manual es un documento vivo, que se actualiza en el mismo PR que agrega un
subcomando nuevo. Si te encuentras con un caso que no está cubierto, abre un
issue en <https://github.com/Guria-Studio/orch/issues> o manda un PR con la
sección que falta.
