# Modelos abiertos con orch

orch es un programa que toma una lista de tareas y entrega cada una a un
programa de IA para programar que está en tu computadora. Esta guía trata de
dejar que un modelo abierto, más barato, haga las tareas pequeñas. No hace falta
que hayas usado orch antes.

Para instalar orch y saber qué son una tarea, una ruta y una corrida, lee las
primeras secciones del [manual](MANUAL.es.md). Aquí necesitas:

- orch instalado;
- una carpeta que sea un repositorio git con al menos un commit;
- `claude` o `codex` instalado y con la sesión iniciada. Las recetas *Económica*
  y *Propia* se rechazan si no hay ninguno de los dos: las tareas grandes
  necesitan a dónde ir.

## Las tres recetas

Una receta escribe una sola vez unos ajustes comunes. No queda anotado cuál
elegiste, así que cada cosa se cambia donde está. Los detalles están en
[CONFIG.md, *Recipes*](CONFIG.md#recipes-f31) (en inglés).

| Receta | Quién hace las tareas pequeñas | Quién revisa | Qué cuesta | A dónde va tu código |
|---|---|---|---|---|
| **Simple** (`simple`) | Claude o Codex, igual que las grandes | otro programa de IA instalado; si hay uno solo, nadie | tu plan de Claude o de Codex | a la empresa de cada programa que uses |
| **Económica** (`economic`) | un modelo de OpenRouter, con [opencode](https://opencode.ai/docs/providers) | [Open Code Review](https://github.com/alibaba/open-code-review) (`ocr`) | tu plan para las tareas grandes, y OpenRouter por token para las pequeñas y las revisiones | también a OpenRouter y a la empresa que sirve el modelo |
| **Propia** (`own`) | un modelo en tu propio servidor, con [pi](https://github.com/earendil-works/pi) | Open Code Review | tu plan para las tareas grandes, las horas de tu servidor, y el revisor si es de pago | también a tu servidor, y al proveedor del revisor |

Tanto el programa que hace una tarea como Open Code Review envían tu código al
proveedor de su modelo. Qué se le envía a `ocr` está descrito en
[CONFIG.md, *Open Code Review*](CONFIG.md#open-code-review-reviewer-ocr).

## Simple

En la carpeta de tu proyecto:

```sh
orch init
orch doctor
orch run
```
`orch init` hace unas preguntas; propone la receta `simple`. Una tarea nunca la
revisa el programa que la escribió, así que para que haya revisión hace falta un
segundo entre `claude`, `codex`, `gemini` u `opencode`.

## Económica

### 1. Una clave de OpenRouter con límite de crédito

Crea una clave en [openrouter.ai](https://openrouter.ai) y **ponle un límite de
crédito**. OpenRouter permite que una clave tenga un límite que se renueva cada
día, semana o mes ([su página de límites](https://openrouter.ai/docs/api/reference/limits)).
orch no puede comprobar que tu clave lo tenga, y no cuenta lo que gasta el
revisor.

### 2. Dale la clave a opencode

La [documentación de opencode](https://opencode.ai/docs/providers) dice que
conectes una cuenta de OpenRouter o que definas `OPENROUTER_API_KEY`. Para
conectarla:

```sh
opencode auth login
```
Compruébalo:

```sh
opencode models
orch recipe models
```
Está bien cuando los dos listan modelos que empiezan por `openrouter/`:

```
opencode  openrouter/deepseek/deepseek-v3.2
opencode  openrouter/qwen/qwen3-coder
```
Una aplicación abierta desde el Finder no ve una clave que solo está exportada
en el archivo de inicio de tu terminal. Una clave guardada con
`opencode auth login` no tiene ese problema.

### 3. Prepara el proyecto

Un proyecto nuevo:

```sh
orch init --recipe economic --exec openrouter/qwen/qwen3-coder --review deepseek/deepseek-v3.2
```
Un proyecto que ya usa orch:

```sh
orch recipe add economic --exec openrouter/qwen/qwen3-coder --review deepseek/deepseek-v3.2
```
Cada ajuste se imprime como `set` (escrito) o `left` (dejado como estaba):

```
Recipe economic:
  set   model_router.yaml claude/sonnet — plans and closes
  set   model_router.yaml opencode/qwen3-coder — does the small tasks
  set   verify.review_model
  set   budgets.yaml conservative.opencode — 20000000 tokens a day
```
En un proyecto que ya existe solo se reemplazan los ajustes que siguen como orch
los escribió, y algunas líneas dicen qué cambiar a mano. En un proyecto nuevo
las tareas pequeñas terminan en una rama local, `orch/work` (ve *Dónde queda el
trabajo*).

El presupuesto de 20 millones de tokens al día es un techo para orch, no para tu
dinero: orch deja de empezar tareas nuevas al llegar a una parte de él (el 70%
con la configuración que recibes). Lo que protege el dinero es el límite de la
clave.

### 4. Prepara el revisor

Instala `ocr` 1.15.1 o más nuevo
([cómo instalarlo](https://github.com/alibaba/open-code-review)), por ejemplo:

```sh
brew install open-code-review
```
orch usa una configuración de `ocr` propia, no la que ya puedas tener. Dale tu
clave y pruébala:

```sh
mkdir -p -m 700 "$HOME/.orch/ocr"
OCR_HOME="$HOME/.orch/ocr" ocr config provider
OCR_HOME="$HOME/.orch/ocr" ocr llm test
```
`ocr llm test` envía una conversación corta al modelo de esa configuración, así
que puede costar dinero. Si imprime un error, arréglalo antes de seguir.

Después, en la carpeta del proyecto, aprueba lo que se va a enviar:

```sh
orch approve ocr
```
Muestra la carpeta, de dónde se clonó y esta frase, y espera a que escribas
`yes`:

```
Open Code Review will send this project's code to OpenRouter (model deepseek/deepseek-v3.2).
```
**Hasta que lo apruebes, o cuando `ocr` falte o falle**, revisa en su lugar otro
programa instalado y gasta su cuota; la tarea dice por qué `ocr` no corrió. orch
no puede aprobarlo por ti.

`orch run` dice al empezar a dónde envía el código Open Code Review, o que te
falta ejecutar `orch approve ocr`. `orch doctor` dice qué falta: el programa, la
clave o la aprobación.

## Propia

### 1. Un servidor con clave

Ejecuta tu modelo en un servidor que hable la API de OpenAI y que **pida una
clave**. Un servidor al que se llega desde internet sin clave lo puede usar
cualquiera que lo encuentre.

### 2. Configúralo en pi

pi lee los servidores de `~/.pi/agent/models.json`
([cómo hacerlo](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/models.md#configure-a-compatible-endpoint)).
Cambia la dirección, el id del modelo y el tamaño de contexto por los tuyos:

```json
{
  "providers": {
    "myserver": {
      "baseUrl": "https://models.example.com/v1",
      "api": "openai-completions",
      "models": [{ "id": "qwen3-coder", "contextWindow": 32768 }]
    }
  }
}
```
Después dale la clave a pi: dentro de `"myserver"`, añade el campo `apiKey`. No
escribas ahí la clave misma. Escribe `$MY_SERVER_KEY` para tomarla de una
variable de entorno con ese nombre, o `!` seguido de un comando cuya salida sea
la clave, como `!cat ~/.config/myserver/key`.

Declara también `contextWindow`: pi supone 128000 cuando no lo dices, y un
servidor más pequeño recibe entonces más de lo que le cabe.

Compruébalo:

```sh
pi --list-models
orch recipe models
```
Está bien cuando tu modelo aparece con su tamaño de contexto:

```
pi        myserver/qwen3-coder  (context 32K)
```
### 3. Elige el revisor y prepara el proyecto

El revisor no puede ser el modelo que hace la tarea. Si tu servidor tiene un
solo modelo, revisa con OpenRouter (`--ocr-provider openrouter` y un modelo de
OpenRouter en `--review`, con la clave y el límite de la receta Económica). Para
revisar en tu propio servidor con un segundo modelo:

```sh
orch init --recipe own --exec myserver/qwen3-coder --review qwen3-coder-small --ocr-provider myserver
```
En un proyecto que ya usa orch, escribe `orch recipe add own` con las mismas
opciones.

Open Code Review tiene su propia lista de proveedores. Añade ahí tu servidor con
el mismo nombre que diste en `--ocr-provider`, y luego prueba y aprueba:

```sh
mkdir -p -m 700 "$HOME/.orch/ocr"
OCR_HOME="$HOME/.orch/ocr" ocr config provider
OCR_HOME="$HOME/.orch/ocr" ocr llm test
orch approve ocr
```
Sin la aprobación revisa otro programa instalado, como en *Económica*.

### 4. Compruébalo

```sh
orch doctor
```
Avisa cuando un servidor en una dirección pública lista sus modelos a cualquiera
sin clave, y cuando una tarea pequeña de pi recibiría el tamaño de contexto que
pi supone. Durante una corrida, orch le pide a tu servidor sus modelos antes de
darle una tarea; si no responde, las tareas que lo necesitan esperan y no
pierden ningún intento ([CONFIG.md](CONFIG.md), *`server`*).

## Las dos a la vez

Prepara el proyecto con *Económica* y después añade *Propia*:

```sh
orch recipe add own --exec myserver/qwen3-coder --review qwen3-coder-small --ocr-provider myserver
```
La segunda receta añade su ruta pequeña y sus límites. Los ajustes del revisor
quedan como los dejó la primera, y lo dice:

```
  left  verify.reviewer — verify.reviewer is already ocr: the review's settings stay
  set   concurrency.per_provider.pi
```
## Comprueba cada paso antes de una corrida

| Paso | Comando | Está bien cuando |
|---|---|---|
| Los programas ven los modelos | `orch recipe models` | tu modelo está en la lista |
| El proyecto está en orden | `orch doctor` | ninguna comprobación está marcada `error`, y al final no dice *Not ready* |
| El revisor responde | `OCR_HOME="$HOME/.orch/ocr" ocr llm test` | no imprime ningún error |
| El revisor está aprobado | `orch approve ocr` | escribiste `yes` |

`orch run` también avisa, antes de empezar, de un programa que no está instalado
o de un modelo que su programa no lista, y sigue:

```
warning: pi/qwen3-coder: pi does not list myserver/qwen3-coder — no key in this environment, or the model is gone
```
Si `orch doctor` dice que a los agentes claude se les negarán las herramientas
de orch, ejecuta `orch claude-permissions`, que muestra las reglas y pregunta
antes de escribirlas.

## Solo las tareas pequeñas, o por un tiempo limitado

```sh
orch run --small
orch run --stop-after 2h
```

`--small` empieza solo las tareas cuya ruta tiene `task_size: small`, las del
modelo abierto. Las demás, y lo que depende de ellas, esperan, y la corrida las
nombra al terminar. `--stop-after` no empieza nada nuevo pasado ese tiempo; lo
que ya está corriendo termina. Puedes usar las dos a la vez.

En la aplicación de escritorio, las dos están en la hoja *Antes de la ejecución*
que se abre antes de iniciar una corrida, como *Solo las tareas pequeñas* y *No
empezar tareas después de (horas)*, junto con lo que la detendría.

## Dónde queda el trabajo, y el pull request

En un proyecto nuevo *Económico* o *Propio*, las tareas terminadas se fusionan en
la rama local `orch/work`. No está activa en tu carpeta, así que la carpeta no
cambia mientras orch trabaja. No se envía nada al remoto.

Para ver lo que tiene, y después abrir un solo pull request con todo (en GitHub,
con `gh`; cambia `main` si no es tu rama principal):

```sh
git log --oneline main..orch/work
git push -u origin orch/work
gh pr create --head orch/work --base main
```
## Un hook para detener una máquina de pago

Si tu servidor es una máquina que pagas por hora, un hook puede detenerla cuando
termina una corrida. Un hook es un comando tuyo que orch ejecuta; vive en tu
computadora y lo apruebas tú
([CONFIG.md, *hooks.yaml*](CONFIG.md#hooksyaml)).

Escribe un script que detenga tu máquina con el comando que documente tu
proveedor, hazlo ejecutable y nómbralo en `~/.orch/hooks.yaml` con su ruta
completa:

```yaml
hooks:
  - events: [run_ended]
    command: ["/full/path/to/stop-machine.sh"]
    timeout_s: 120
```
Después, en una terminal, dentro de un proyecto:

```sh
chmod +x /full/path/to/stop-machine.sh
orch approve hooks
```
**Configura también el apagado por inactividad de la propia máquina.** Un hook
solo corre cuando una corrida termina de ejecutarse: un orch al que matan, o una
computadora que se suspende o se queda sin energía, no ejecuta nada, y una
corrida que está esperando a tu servidor no ha terminado.

## Modelos sugeridos

Leídos el **2026-12-26**. Los precios y los modelos cambian seguido. **Ninguno se
probó con orch**: son un punto de partida.

| Trabajo | Modelo | Precio leído, por millón de tokens (entrada / salida) |
|---|---|---|
| Tareas pequeñas | [`qwen/qwen3-coder`](https://openrouter.ai/qwen/qwen3-coder) | $0.30 / $1.00 |
| Revisión | [`deepseek/deepseek-v3.2`](https://openrouter.ai/deepseek/deepseek-v3.2) | cerca de $0.26 / $0.38 a $0.80 |

Los proveedores de un mismo modelo cobran precios distintos; la página del modelo
los lista.

Para volver a elegir: ejecuta `orch recipe models` para ver lo que lista tu
programa, mira el precio, el tamaño de contexto y si el modelo llama herramientas
en su página de [openrouter.ai/models](https://openrouter.ai/models), y después
de algunas tareas compara las rutas con:

```sh
orch metrics
```
En tu propio servidor, usa el mejor modelo de programación que pueda tener con
un contexto del tamaño que declaras.

## Probado / Sin probar

| Qué | Estado |
|---|---|
| Las tres recetas escriben sus ajustes | Probado: los tests de orch, y `orch init` contra programas de reemplazo |
| Un modelo de OpenRouter haciendo tareas con la receta *Económica*, de principio a fin | Sin probar |
| Un modelo real tuyo a través de pi | Sin probar |
| Open Code Review con un modelo en tu propio servidor | Sin probar |
| Un modelo servido desde Google Colab (por ejemplo en una L4) | Sin probar |

## Google Colab

**Sin probar, y una zona gris.** La
[FAQ de Colab](https://research.google.com/colaboratory/faq.html) pone
"connecting to remote proxies" (conectarse a proxies remotos) entre lo que no
permite, y restringe más los entornos gratuitos. Servir un modelo desde Colab a
tu computadora bien puede leerse así. Lee la FAQ y decide tú; esta guía no da
pasos para hacerlo. La FAQ también dice que los entornos inactivos se cortan.

Una máquina propia, o una GPU alquilada, son las formas que describe esta guía.
