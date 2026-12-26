# Spec Format — Atomizer

Este documento describe el formato de specs markdown que el módulo
`orchestrator.atomize` sabe parsear para generar / actualizar `tasks.json`.

El parser vive en `internal/atomize/parse.go`. Regla de oro: **si algo no
matchea el formato, se ignora**, y sólo emite warning lo que parece escrito para
ser leído (ver *Limitaciones*):

- un header que parece de fase, paquete o task;
- un campo con label desconocido dentro de una task;
- dentro de una task, una línea que parece un campo y no lo es, un campo
  repetido, un path de `Files` que no se tomó, una estimación que no empieza con
  un número y un título de task en negrita.

Un warning no cambia lo que se lee ni el exit code.

---

## Jerarquía de headers

Tres niveles obligatorios: **fase → paquete → task**.

| Nivel   | Sintaxis                          | Ejemplo                                  | Efecto                                   |
| ------- | --------------------------------- | ---------------------------------------- | ---------------------------------------- |
| Fase    | `# F<n> — <título>`               | `# F1 — Auth + Marketplace core`         | Setea `task.phase = <n>` para las tasks |
| Paquete | `## F<n>.<pkg> — <título>`        | `## F1.1 — Package: authentication`      | Sólo agrupamiento visual                 |
| Task    | `### F<n>.<pkg>.T<n> — <título>`  | `### F1.1.T9 — Presentation: SignIn`     | Crea una task. ID = `F<n>.<pkg>.T<n>`   |

Reglas:

- El separador entre `F<n>...` y el título puede ser `—` (guión largo), `–`,
  `-` (guión corto) o `:`. Todos los espacios alrededor son tolerados. orch
  escribe `—`.
- Los números son enteros (`F1`, no `F01`). Un `phase` es un `int`.
- El `title` de una task es todo lo que va después del separador (puede
  contener `:`).

## Campos declarativos (bullets)

Dentro de una task, cada campo va como bullet:

```markdown
- **Modelo**: claude-sonnet-4-6
- **Estimación**: 8h
- **Razón**: Explicación corta del "por qué este modelo".
- **Dependencies**: F1.1.T8, F1.1.T5
- **Files**:
  - `lib/features/auth/presentation/screens/auth_sign_in_screen.dart`
  - `lib/features/auth/presentation/widgets/social_login_row.dart`
```

### Labels aceptados (case-insensitive)

| Label ES        | Label EN       | Campo destino     |
| --------------- | -------------- | ----------------- |
| `Modelo`        | `Model`        | `model`           |
| `Estimación`    | `Estimate`     | `estimateHours`   |
| `Razón`         | `Reason`       | `reason`          |
| `Dependencies`  | `Deps`         | `dependencies`    |
| `Files`         | `Archivos`     | `files`           |

Cualquier otro label emite warning y se ignora.

### Parseo de valores

- **Estimación**: soporta `8h`, `1.5h`, `30m`, `2d` (donde `d` = 8h laborales).
  Sin unidad se asume horas. Basura → `0.0`; si no está vacía, con warning.
- **Dependencies**: lista separada por `,` o `;`. NO se valida que existan.
- **Files**: dos formatos:
  - Inline: `- **Files**: \`lib/x.dart\``
  - Sub-bullets: bullet parent sin valor, seguido de bullets anidados con
    backticks alrededor del path. Los sub-bullets siguen hasta que aparece
    otro bullet de campo o un header.

## Descripción

Todo texto entre el header de task y el primer bullet `- **Campo**` (o el
próximo header) es la `description`. Se preserva multiline, útil para user
stories:

```markdown
### F1.1.T9 — Presentation: AuthSignInScreen

Como usuario, quiero una pantalla de login clara con email/password
+ Apple/Google buttons + link a reset password + link a signup.

- **Modelo**: claude-sonnet-4-6
```

## `spec_ref` auto-generado

El parser calcula `specRef = "<relpath desde docs/>#<task-id>"`.

Ejemplo: si el spec vive en `/proyecto/docs/f1-auth.md` y `--specs-dir` es
`/proyecto/docs`, entonces:

```
specRef = "f1-auth.md#F1.1.T9"
```

Si el spec cae fuera de `--specs-dir` (edge: `--file /otro/lado.md`), se usa
sólo el basename.

## Defaults para tasks nuevas

Cuando el atomizer crea una task NUEVA (ID no existe en `tasks.json`):

| Campo      | Default           |
| ---------- | ----------------- |
| `status`   | `"backlog"`       |
| `files`    | `[]` (o lo parseado del spec, si vino)   |
| `comments` | `[]`              |

Los defaults de `files` y `comments` para tasks NUEVAS incluyen lo que venga
del spec. Para tasks EXISTENTES, `files` y `comments` **NUNCA se pisan** —
son runtime state.

## Regla de merge (crítica)

Al mergear contra `tasks.json` existente:

- **Task nueva** (ID no está en `tasks.json`) → append al final.
- **Task existente** (ID ya está):
  - Se **actualizan**: `title`, `description`, `model`, `reason`,
    `dependencies`, `estimateHours`, `specRef`, `phase`.
  - Se **preservan sin tocar**: `status`, `comments`, `files`.
- **Task huérfana** (existe en `tasks.json` pero no en specs actuales):
  - **NUNCA se borra**. Se lista en el diff como "huérfana".
  - Puede ser una task removida de la spec (limpiala a mano si querés) o
    simplemente no está incluida en este scan (ej: pasaste `--file` con un
    solo archivo).
- **IDs viejos** (`R-001`, `B-003`, formato pre-atomizer) coexisten con los
  nuevos. El parser sólo genera IDs `F<n>.<pkg>.T<n>` — nunca los toca.

## Convivencia con IDs legacy

Tasks preexistentes con IDs tipo `R-001` (formato viejo, previo al atomizer) NUNCA son
tocadas por el atomizer:

- No se detectan como duplicadas (el parser sólo genera `F<n>.<pkg>.T<n>`).
- Se listan como huérfanas de formato legacy en el diff (sección separada
  para no ensuciar el output).
- Sus campos (`status`, deps, files, etc) quedan tal cual.

## Ejemplo completo

```markdown
# F1 — Auth + Marketplace core

Fase inicial: auth + core del marketplace.

## F1.1 — Package: authentication

Todo lo relacionado con onboarding y sesión de usuario.

### F1.1.T9 — Presentation: AuthSignInScreen

Como usuario, quiero una pantalla de login clara con email/password
+ Apple/Google buttons + link a reset password + link a signup.

Debe cumplir la guía visual del design system y ser accesible (WCAG AA).

- **Modelo**: claude-sonnet-4-6
- **Estimación**: 8h
- **Razón**: UI con lógica visual, Sonnet.
- **Dependencies**: F1.1.T8, F1.1.T5
- **Files**:
  - `lib/features/auth/presentation/screens/auth_sign_in_screen.dart`
  - `lib/features/auth/presentation/widgets/social_login_row.dart`

### F1.1.T10 — Presentation: AuthSignUpScreen

Similar a T9, pero flujo de signup.

- **Modelo**: claude-sonnet-4-6
- **Estimación**: 6h
- **Razón**: UI signup.
- **Dependencies**: F1.1.T8
```

Este spec produce dos tasks (`F1.1.T9`, `F1.1.T10`), ambas en `phase = 1`,
con `specRef = "<file>.md#<id>"`.

## Limitaciones conocidas del MVP

- No soporta multi-unidad en estimación (`2d 4h` → toma sólo `2d`).
- No soporta headers de nivel > 3 dentro de una task (H4 se traga como
  parte de la description o queda ignorado según posición), sin warning
  aunque empiece con un ID.
- Un header de 1 a 3 `#` que empieza con un ID de fase, paquete o task (`F1`,
  `F1.2`, `F1.2.T3`, sin distinguir mayúsculas) y no matchea ninguna de las
  tres sintaxis emite un warning con archivo, línea y la forma correcta: sin
  separador o con otro (`F1.1.T2. Título`), nivel equivocado (una task en
  `##`), sin espacio tras el `#` o con un espacio no separable, de 1 a 3
  espacios antes del `#`, ID en minúsculas, mal formado (`F1.1.2`, `F1.T2`;
  la forma correcta es entonces genérica) o sin título. No se avisa dentro de
  bloques de código ni de comentarios HTML.
- Ese header cierra la task anterior, así sus campos no se mezclan con ella,
  **sólo si no puede ser otra cosa**: un ID de task o de paquete, o un ID de
  fase seguido de un separador (`—`, `–`, `-`, `:`) o del fin de línea. Un ID
  de fase seguido de texto (`# F1 score`) sólo emite el warning y la task
  sigue leyendo. Sin espacio tras el `#` y sin separador (`#f87171`, `#F00`)
  no es un header: ni warning ni corte.
- Una task con separador pero sin título (`### F1.1.T2: `) se crea igual, con
  el título vacío, y emite un warning.
- Lo que una task tiene y no se leyó emite **un solo warning por task**, con la
  línea del archivo de cada problema y la forma correcta:

  ```
  f1.md:18: task F1.1.T2: no se leyó: línea 18 (campo Model), línea 19 (campo Estimate), línea 22 (archivo src/a.go). Forma correcta: '- **Model**: valor'; los archivos, uno por línea entre backticks
  ```

  Se avisa de:
  - **un campo mal escrito**, con un label de la tabla de arriba: los dos puntos
    dentro de la negrita (`- **Model:** x`), negrita sin dos puntos
    (`**Estimate** 2h`), negrita sin bullet (`**Model**: x`), bullet sin negrita
    (`- Model: x`), una nota entre el label y los dos puntos (`- **Files** (new):`)
    o un espacio no separable, que el warning nombra porque no se ve;
  - **un campo repetido**: el segundo reemplaza al primero (`Files` se suma).
    Suele ser un header que no se leyó, por ejemplo un `####`, y dos tasks quedan
    en una;
  - **un path que no se tomó**: un bullet de `Files` que no es sólo un path entre
    backticks (`- src/a.go`, o un path con una nota detrás), los paths que siguen
    —ese bullet corta la lista— y, en un `Files` de una sola línea, los que están
    fuera de los backticks (`` `src/a.go`, src/b.go ``), salvo entre paréntesis.
    Sin backticks, un path es lo que lleva `/` o una extensión conocida; si no hay
    nada más, también una palabra con un punto (`go.sum`, `.env.example`);
  - **una estimación que no empieza con un número** (`~2h`, o un comentario HTML
    delante). La vacía no: de esa avisa `orch validate`;
  - **un título de task en negrita** (`**F1.1.T3 — Título**`) solo en su línea,
    si el archivo no define esa task.
- Ante la duda no se avisa. La negrita sin dos puntos y el bullet sin negrita
  también son como empieza una frase, así que cuentan sólo si siguen con un valor
  de ese campo (`**Files** under src/` no lo es) o, con dos puntos, justo debajo
  de otro campo; tras un header del documento (`## Decisiones`), también la
  negrita con dos puntos. Un campo mal escrito en la descripción no se avisa si
  la task sí lo da más abajo. En `Files`, un texto sin ningún path (`ninguno`)
  tampoco. Nada de esto se avisa dentro de bloques de código, de comentarios HTML
  ni de citas; un comentario o un bloque `~~~` sin cerrar llega hasta el próximo
  header de task.
- El preview muestra 10 warnings: primero los de una task que falta (header sin
  leer, título en negrita, ID duplicado) y después el resto. `--list` los muestra
  todos.
- Lo que está en un bloque de triple backticks se saltea entero: no se leen
  headers ni campos y no pasa a la description. Si falta el cierre, se saltea el
  resto del archivo. Un bloque `~~~` o un comentario HTML no esconde nada: un
  header o un campo adentro se lee igual — evitalo.
- El parser es tolerante: labels desconocidos → warning + skip. NO falla.
- Si dos specs definen la misma task ID, gana el que se procesó último
  (walking lexicográfico → el "más nuevo" en orden alfabético).
