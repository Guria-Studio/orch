# orch — Manual do usuário passo a passo (CLI em Go)

> Também disponível em: [English](MANUAL.en.md) · [Español](MANUAL.es.md)
>
> Este manual documenta o binário em **Go** do `orch` — a reescrita como
> binário único. Cada comando abaixo é a saída real de `orch --help` num
> binário compilado; a referência completa de flags fica em
> [`CLI.md`](CLI.md), que é a fonte de verdade com a qual este manual é
> mantido em sincronia. Procurando o antigo `orch` em Python? Veja
> [Python legacy](#python-legacy) no final.

**O orch roda agentes de IA como uma equipe e mostra ao seu cliente uma página
ao vivo, não uma thread de status.** É para freelancers e agências que
constroem com IA: divide o trabalho num grafo de tarefas, roda cada uma na CLI
de agente de código para a qual você a roteia, em paralelo, e mantém uma página
que o seu cliente pode abrir para ver em que pé está o trabalho. Sem cliente? A
mesma página é o seu próprio painel de status.

```bash
curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh
cd my-project                        # a git repository
orch start "what you want to build"
```

`orch start` configura o projeto com as CLIs de IA que encontra, deixa o claude
(ou o codex) planejar a ideia com você, estima o plano e roda as primeiras tarefas com o
dashboard aberto. O resto deste manual é esse mesmo caminho passo a passo, e o
que vem depois: `orch run` para as tarefas restantes, `orch dashboard` para
acompanhar e revisar o trabalho, e `orch publish` para a página do cliente.

**Tempo total de setup**: ~2 minutos (um `curl | sh`, sem Python, sem venv).
**Tempo por feature**: alguns minutos escrevendo o spec + execução sem supervisão.

---

## Conteúdo

1. [Instalação](#1-instalação)
2. [Criar um projeto novo](#2-criar-um-projeto-novo)
3. [Escrever specs e atomizá-los em tasks.json](#3-escrever-specs-e-atomizá-los-em-tasksjson)
4. [Revisar o plano antes de rodar](#4-revisar-o-plano-antes-de-rodar)
5. [Run — despachar tarefas para os agentes de IA](#5-run--despachar-tarefas-para-os-agentes-de-ia)
6. [Abrir o dashboard](#6-abrir-o-dashboard)
7. [Inspecionar uma execução: status, tasks, events, logs](#7-inspecionar-uma-execução-status-tasks-events-logs)
8. [Corrigir coisas à mão: task set, task-status, reset](#8-corrigir-coisas-à-mão-task-set-task-status-reset)
9. [O roteador de modelos](#9-o-roteador-de-modelos)
10. [Inspecionar a config](#10-inspecionar-a-config)
11. [MCP — deixar um agente controlar o orch diretamente](#11-mcp--deixar-um-agente-controlar-o-orch-diretamente)
12. [Instalar as skills do orch](#12-instalar-as-skills-do-orch)
13. [Quando algo falha](#13-quando-algo-falha)
14. [Atualizar o orch](#14-atualizar-o-orch)
15. [Funcionalidades por camada](#15-funcionalidades-por-camada)
16. [Python legacy](#python-legacy)

---

## 1. Instalação

```bash
curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh
```

Baixa o tarball certo para `linux`/`darwin` × `amd64`/`arm64` a partir do
último GitHub Release, verifica o checksum e instala em
`~/.local/bin` (use `INSTALL_DIR=...` para mudar). Sem toolchain de Go,
sem Python, sem dependências para resolver — `orch` é um único binário estático.
Um download cujo checksum não pode ser conferido, ou não bate, não é instalado.

Ou a partir do código, só a CLI (`go install github.com/Guria-Studio/orch/cmd/orch@latest`, Go ≥ 1.26): compila sem os bundles web, então `orch dashboard` e `orch publish` precisam do script ou de um tarball do release.

Ou baixe um tarball diretamente da
[página de Releases](https://github.com/Guria-Studio/orch/releases) e
coloque `orch` no seu `PATH` você mesmo. Veja [`RELEASING.md`](RELEASING.md)
para o esquema completo de tags e como os releases são construídos.

Os arquivos de cada release levam uma attestation assinada de build
provenance: a prova de que o workflow de release deste repositório os
construiu a partir daquele tag. Com a [CLI do GitHub](https://cli.github.com),
confira um tarball que você baixou:

```bash
gh attestation verify orch_vX.Y.Z_linux_amd64.tar.gz --repo Guria-Studio/orch
```

ou deixe o script conferir:
`curl -fsSL …/install.sh | ORCH_VERIFY_ATTESTATION=1 sh`.

Verifique:

```bash
orch --version
orch --help
```

`orch --help` lista os comandos por camada: *Start a project*, *Run tasks*,
*Follow progress*, *Deliver results*, *Integrations*, *Advanced*.

### CLIs de IA que você precisa

Pelo menos **uma** destas no seu `PATH`, autenticada com uma assinatura
ou API key. O orch despacha para as oito, e um mesmo projeto pode
misturá-las — cada tarefa vai para a CLI para a qual o seu modelo é roteado
([§9](#9-o-roteador-de-modelos)):

- **`claude`** — Claude Code CLI (Anthropic)
- **`codex`** — Codex CLI (OpenAI)
- **`gemini`** — Gemini CLI (Google)
- **`opencode`** — OpenCode (qualquer provedor para o qual esteja configurado)
- **`agy`** — Antigravity CLI (Google; várias famílias de modelos atrás de uma só CLI)
- **`muse`** — Muse Code (Meta). O orch o roda sem aprovações e sem o seu
  sandbox (`--approval-mode never --disable-sandbox`), para que o agente
  possa reportar sua tarefa como concluída
- **`pi`** — pi coding agent (qualquer provedor para o qual esteja configurado).
  Não tem prompts de permissão nem MCP: seus agentes reportam com
  `scripts/task-finish.sh`
- **`acp`** — qualquer agente [Agent Client Protocol](https://agentclientprotocol.com),
  pela ponte do próprio orch (`orch acp run`): o `cli_model` da rota nomeia
  o agente

Você só precisa das CLIs para as quais suas tarefas são de fato roteadas.

Para deixar as tarefas pequenas com um modelo aberto, mais barato, siga o
[guia de modelos abertos](OPEN-MODELS.pt.md) ([en](OPEN-MODELS.en.md) ·
[es](OPEN-MODELS.es.md)).

Rode `orch doctor` a qualquer momento para ver o que está realmente
acessível — veja [§13](#13-quando-algo-falha).

---

## 2. Criar um projeto novo

**O caminho curto**: num repositório git, `orch start "o que você quer construir"`
faz esta seção inteira e a §3 por você — cria o projeto com as CLIs do seu
PATH, instala as skills de planejamento, deixa o claude planejar a ideia com
você (`/orch-plan`; o codex planeja quando o modelo premium do projeto é do
codex ou o claude não está instalado, e sem nenhum dos dois o start para antes
de escrever qualquer coisa), valida e estima o plano, e oferece rodar as duas primeiras
tarefas com o dashboard aberto. O resto desta seção é o mesmo caminho passo a
passo.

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

Rode **sem argumentos**, no diretório do seu projeto, e ele faz três
perguntas — project id (padrão: o nome do diretório), template (padrão:
blank) e a confirmação —, então dar Enter em todas deixa um projeto que roda.
Ele cria o projeto no **diretório atual**, escolhe os modelos padrão entre as
CLIs de IA que encontra no `PATH` (primeiro claude, depois codex, gemini,
opencode, agy, muse, pi) e grava a branch do seu repositório como
`dispatch.base_branch`. `orch init --advanced` pergunta também o root, o
backend de estado, o preset de orçamento, o spec root, os modelos por tier e o
layout openspec.

```bash
orch init
```

Isso escreve `.orchestrator/config.yaml`, `.orchestrator/model_router.yaml`,
`tasks.json` e (com `--sdd`) um layout `openspec/`. Também escreve um
`.mcp.json` apontando para `orch mcp` — veja
[§11](#11-mcp--deixar-um-agente-controlar-o-orch-diretamente) — que fica
intocado num novo `init`, `--force` incluído, já que pode já listar outros
servidores MCP do seu projeto.

Um agente reporta sua tarefa com `scripts/task-finish.sh` /
`task-block.sh` e as ferramentas MCP do orch, e uma CLI rodando headless recusa
o que não tem uma regra. Por isso `orch init` e `orch start` **concedem por
padrão as permissões básicas do orch** a cada CLI para a qual o projeto roteia
e que está no seu `PATH` — nunca a uma que ele não usa, e só essas regras
restritas, nunca uma flag que pula permissões: as do claude no
`.claude/settings.json` do projeto, as do agy em
`~/.gemini/antigravity-cli/settings.json` (fora do projeto, então o caminho e
cada regra adicionada são impressos). O wizard pergunta e Enter aceita; `init`
em modo batch e `start --yes` simplesmente as escrevem. `--no-permissions` não
escreve nada e cita `orch claude-permissions` / `orch agy-permissions`, que as
adicionam depois. codex, opencode e muse não precisam de nada escrito;
`orch doctor` informa cada CLI (gemini como desconhecido). O gemini recusa uma
pasta que não foi marcada como confiável, e cada tarefa roda num worktree novo,
então o orch define `GEMINI_CLI_TRUST_WORKSPACE=true` em cada dispatch do
gemini; defina como `false` no seu ambiente para manter esse controle.

As regras do orch não bastam para um agente do claude verificar o seu
trabalho: quando o Done-when dele é que os testes passem, ele precisa rodar
`pnpm`, `uv` ou `docker compose`, e o claude recusa. `orch doctor`
(`claude.toolchain`) e `orch run` comparam cada comando que os checks do projeto
rodam (`verify.commands`, ou o que o verify detecta quando não há), com os seus
argumentos, com as regras deny, ask e allow, nessa ordem como o claude; citam a
regra de cada comando que o claude não receberia e os comandos que uma regra deny ou ask
recusa (um agente headless não pode responder um ask). `orch claude-permissions`
adiciona as que faltam depois de perguntar; uma regra deny ou ask é você quem
remove. `init` e `start` nunca as escrevem sozinhos.

Depois o `orch claude-permissions` oferece o resto do que falta, em grupos: listar
e contar arquivos e as ferramentas deste projeto (recomendados), ler o conteúdo
de arquivos (depois de recusado), páginas web, editar arquivos e os checks em
outras formas (você decide), outros programas,
apagar arquivos e sair do projeto (arriscados).
Inclui o que foi recusado em execuções anteriores. `--recommended` adiciona os
grupos recomendados sem perguntar. O que você concede chega à próxima tentativa
de qualquer tarefa, esteja em um commit ou não; só uma pessoa pode conceder,
nunca um agente nem uma execução.

Os agentes recebem só o que você aprovou (fica no seu próprio
`~/.orch/claude-grants.json`): os settings do projeto não aprovam nada
sozinhos, então depois de atualizar rode `orch claude-permissions` uma vez.
Depois que você respondeu, o que não aprovou fica proibido para os agentes
claude (nunca as ferramentas básicas sem argumentos, nem o que os seus
próprios settings do claude permitem).
`--approved` e `--revoke` listam o aprovado e o retiram. Enquanto um arquivo de
settings do claude não puder ser lido, as tarefas do claude esperam e a execução
diz por quê. O claude também lê por conta
própria os settings do próprio projeto, e o orch não consegue impedir o que ele
aplica deles. Sem sandbox, um agente que pode rodar as ferramentas do projeto
roda código com o seu usuário: as regras não são um muro em volta dele. Um
agente que pode editar arquivos e rodar os checks do projeto pode rodar tudo o
que esses arquivos disserem; é o sandbox que limita isso. Os agentes de uma rota `acp` não usam essas permissões: o orch permite cada
pedido uma vez, inclusive o que você recusou. Por isso, onde você já respondeu ou
decidiu algo sobre um agente ACP,
uma execução desassistida só inicia um agente ACP depois de
`orch approve acp <agente>`; as tarefas dele esperam até lá. O chat não é
segurado: ele pergunta cada pedido a você. Em
[CONFIG.md](CONFIG.md#approving-an-acp-agent) está o que a aprovação não cobre
(um pacote fixado pela versão, não pelo conteúdo).

Um projeto novo vem com `report_findings.enabled: false`: o wizard e o
`orch start` perguntam uma vez, com **não** por padrão, e dizem como ligá-lo
(`orch init --report-findings`, ou `report_findings.enabled: true` em
`.orchestrator/config.yaml`). Ligado, os agentes que encontram um bug no próprio
orch **enfileiram** um relatório no banco de dados do projeto: nada sai da
máquina e nada é publicado por conta própria. Você lê cada um, com o título e o corpo como seriam publicados
em Guria-Studio/orch com o seu login do `gh`, com `orch findings` ou na página
System › Findings do dashboard, e envia (`orch findings send ID`) ou descarta.
Enviar abre uma issue pública com seu login do `gh`, então os botões
Enviar/Descartar do dashboard só funcionam a partir desta máquina; aberto por
um túnel ou de outro dispositivo na rede eles ficam desabilitados com esse
comando como dica (`orch findings send ID`, ou abra o dashboard em
`http://127.0.0.1:<port>`, por exemplo via `ssh -L`). O `orch run` e o Now
dizem quantos esperam. Veja
[`DOGFOODING.md`](DOGFOODING.md).

Um projeto em branco começa com **uma tarefa de exemplo**, `F0.T1` ("Add a
Getting started section to README.md"), no modelo mais barato de uma CLI
instalada, para que o primeiro `orch run` mostre um agente trabalhando. Cada
tarefa parte de um commit, então primeiro faça commit do que o init escreveu —
o init avisa quando o repositório não tem nenhum:

```bash
git add -A && git commit -m "orch init"
orch run
```

Sem remote do git, o trabalho fica na branch local `orch/<task-id>` de cada
tarefa: sem push e sem pull request.

Um projeto com template (`--template`) já vem com tarefas reais e roteadas
em `tasks.json` — `orch tasks` funciona na hora, sem precisar atomizar
nada para experimentar o resto deste manual.

---

## 3. Escrever specs e atomizá-los em tasks.json

Specs são arquivos markdown em `<project-root>/docs` (ou onde
`spec_root` em `config.yaml` apontar) no formato descrito em
[`SPEC-FORMAT.md`](SPEC-FORMAT.md). `orch atomize` os lê e faz merge
das tarefas novas em `tasks.json` — **somente leitura, a menos que você passe
`--apply`**:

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

(O texto de ajuda das flags está em espanhol no binário hoje — é a saída
real, não um erro deste manual.)

```bash
# Preview: lê cada spec no diretório de specs, mostra um diff, não escreve nada
orch atomize

# Só um arquivo
orch atomize --file specs/f1-auth.md

# Apply — escreve tasks.json (com backup tasks.json.bak-<ts>, a menos que use --no-backup)
orch atomize --file specs/f1-auth.md --apply
```

**Garantias**: idempotente (rodar de novo com o mesmo spec não mexe nos
IDs de tarefas existentes, só adiciona os novos); uma tarefa que cita um
modelo que não está em `model_router.yaml` é pega pelo `orch validate` /
no dispatch, não é aceita em silêncio; blocos de código cercados num spec
são ignorados pelo parser (assim um spec de exemplo dentro de
`specs/README.md` não é importado como tarefas reais).

**As tarefas novas ficam em `backlog`**, e o `orch run` nunca despacha uma
tarefa em backlog. O `--apply` termina dizendo isso, com o comando que as
promove — `orch task set --id F1.1.T1 --status todo` para uma, um loop
`for id in …; do …; done` sobre o mesmo comando para várias. Promova as que
você quer rodar. Se esquecer, o `orch run` (e o `orch estimate`) dizem
quantas tarefas continuam em backlog e imprimem o mesmo comando, em vez de só
"nothing is ready".

---

## 4. Revisar o plano antes de rodar

O comando `run` do binário em Go **não tem flag `--dry-run`** — é uma
lacuna conhecida e documentada em relação ao Python (veja a linha de `run` em
[`CLI.md`](CLI.md)). Para ver antes o que uma execução faria, use os
comandos de somente leitura:

```bash
# Tudo que está errado no DAG ou no roteamento, antes de gastar um token
orch validate

# O que está pronto para despachar agora
orch tasks --status todo

# O grafo de dependências, como Graphviz DOT
orch graph | dot -Tpng -o plan.png

# O que a próxima execução despacharia, e quanto custaria e levaria
orch estimate
```

`orch validate` roda os checks do preflight do Python que já têm um
lugar em Go hoje: carregamento de config/router/tasks, schema, ciclos de
dependência e rotas de modelo não resolvidas. Exit code `0` limpo, `2` se
encontrou pelo menos um erro. Também imprime conselhos (`advice`) sobre o
tamanho das tarefas e as estimativas que faltam. Os conselhos não mudam o
exit code.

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

Rode também `orch doctor` aqui (veja [§13](#13-quando-algo-falha)) — ele
cobre o lado do ambiente que `validate` não cobre: CLIs de provedor que estão
de fato no `PATH`, prontidão do VCS, worktrees órfãos, sanidade do preset de
orçamento, saúde do SQLite.

---

## 5. Run — despachar tarefas para os agentes de IA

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
# Despacha tudo que está pronto, sem perguntar
orch run

# Pergunta antes de cada tarefa marcada como crítica
orch run --mode semi

# Isola cada tarefa no seu próprio git worktree/branch e abre um PR por tarefa
# quando dá certo (precisa de dispatch.worktree_mode / vcs.auto_pr — veja CONFIG.md)
orch run --worktree-mode

# Ainda não há remote para fazer push
orch run --no-push
```

**Ctrl-C** termina o trabalho em andamento antes de sair, com exit code
**130**. Um **segundo** Ctrl-C manda SIGKILL para todos os grupos de
processos filhos na hora.

**Modo worktree**: cada tarefa ganha seu próprio git worktree e branch, em
`<project>.worktrees/<task-id>/` ao lado do projeto (veja `CONFIG.md`); quando
dá certo, o `orch` faz commit, push e — se `vcs.auto_pr` estiver ativo — abre
um PR para `dispatch.base_branch`, e deixa a tarefa `in-progress` para o poller
de CI. Um check de CI verde a marca como `done` (e também faz o merge, se
`github.auto_merge` estiver ativo — um merge recusado porque a base acabou de
mudar é tentado de novo por alguns minutos, e um PR atrás da sua base é
atualizado antes, para que as dependentes partam de uma base que tem o código;
um merge que nunca entra é informado com o erro do próprio gh no evento
`pr_auto_merge_failed` e na nota da tarefa); um vermelho volta para o
agente com os logs da falha, uma vez por padrão, e depois `blocked` — ou, numa
rota pequena, vai para uma mais forte (*Timeouts e CI vermelho*, no §9). Um vermelho que o
GitHub causou por nunca iniciar o job (billing do Actions, o limite de gastos)
é bloqueado na hora com esse motivo, sem gastar nova tentativa. Um PR em
conflito com sua base é atualizado no trabalho guardado da tarefa: o orch faz
merge da base e push quando o merge entra limpo, sem agente — com
`verify.enabled`, depois de rodar de novo os checks do verify local sobre o
merge, assim um merge limpo que quebra um teste volta ao agente em vez de ir
para o PR; senão o agente
recebe os arquivos em conflito e os commits da base por trás deles para
resolver, `retry.conflict` vezes (1 num projeto novo; uma config sem a chave
mantém o bloqueio de antes) antes de a tarefa ser bloqueada citando os
arquivos. Uma execução que abre um PR termina antes de acompanhar o CI desse
PR — uma execução que termina verde é percebida no *próximo* `orch run`, igual
ao Python.

**Fila de merge** (`merge_queue.enabled`, desligada por padrão, precisa de
`github.auto_merge`): os PRs verdes fazem merge um por vez — por fase e depois
por quantas tarefas dependem de cada um — e cada um antes é atualizado com a
`main` e, se isso o mudou, verificado de novo (checks e E2E, não a revisão
LLM) e enviado, para o CI rodar sobre o que vai de fato para a `main`. Um
conflito, um re-verify que falha ou uma checagem semântica em modo bloqueio
devolve a tarefa ao agente. Se a branch tem a merge queue do GitHub ligada, o
orch deixa a ordem com ela. A fila aparece na página CI do dashboard. Veja
`merge_queue` em `docs/CONFIG.md`.

**Quão bem o radar de conflitos prevê** (`radar: warn`, o padrão): `orch radar
report` conta, nos últimos 30 dias (`--since 7d`, `72h`, `all`), os avisos do
radar (duas tarefas que declaram os mesmos arquivos, dois PRs abertos que
conflitam) e as colisões que aconteceram de fato (um PR ou um land local em
conflito com a base, um merge limpo da base que quebrou o verify local, uma
checagem semântica que barrou um merge), e quais delas tiveram um aviso antes:
acerto (colisões previstas) e precisão (pares avisados que colidiram mesmo),
com cada colisão e o que a previu; `--json` para scripts.

**Colisões que o git não vê** (`semantic_checks`, #522): duas tarefas que
adicionam cada uma a migração `005`, ou registram cada uma `GET /api/tests`,
fazem merge limpo e quebram a `main` juntas. Regras no `config.yaml` as pegam —
`sequence` (nomes de arquivo), `unique_key` (linhas adicionadas) ou `command`
(seu script) — quando o PR abre (aviso) e antes de o orch fazer o merge ou o
land (`mode: block` devolve a tarefa ao agente). O `orch init` escreve a regra
de migrações do stack que encontra (Alembic, Django, Supabase, SQL numerado).
Veja `semantic_checks` em `docs/CONFIG.md`.

**Conhecimento do projeto** (`knowledge.enabled`, ligado num projeto novo): o
que uma tarefa aprende chega às tarefas seguintes. As lições são arquivos
markdown curtos em `.orch/knowledge/`, commitados e revisados como qualquer
outro arquivo. Um agente registra uma com a ferramenta MCP `orch_learn` (ela
entra no PR dele); o orch escreve um rascunho quando o verify local rejeitou
uma tentativa e a seguinte passou, ou quando o agente resolveu um PR em
conflito; você adiciona as suas com `orch knowledge add`. Cada prompt de
dispatch leva as poucas mais relevantes em `Project knowledge` — primeiro
aquelas cuja `area` cobre os arquivos da tarefa. `orch knowledge list` /
`show` / `rm` cuidam delas e `orch knowledge stats` compara o sucesso de
primeira antes e desde a primeira lição. Veja
[`CONFIG.md`](CONFIG.md#knowledge--new-451).

**Verify local com o app da tarefa** (`verify.app`): o orch sobe o app no
worktree da tarefa, com o `.env` da tarefa, antes de rodar os testes E2E, uma
vez por verify de cada tarefa. Um app que migra o banco ao subir, inicia jobs
agendados ou chama provedores reais faz isso toda vez. Então aponte-o para um
banco e serviços que só essa tarefa usa. `dispatch.isolate_compose` isola só os
contêineres dentro do projeto compose da tarefa, não um banco para o qual o
`.env` aponte fora dele. Veja
[`CONFIG.md`](CONFIG.md#verify--new).

**Concorrência, orçamentos, novas tentativas** são todos definidos por config,
não por flags — veja [`CONFIG.md`](CONFIG.md).

**A janela de orçamento é por projeto.** `budgets.yaml` conta os dispatches
deste projeto, ponderados (leituras de cache a 10%, escritas a 125%), contra um
`token_budget` que você calibra; não é a cota do seu plano, que outros projetos
e o seu próprio terminal compartilham. claude e codex reportam as janelas reais
do plano, de 5 horas e semanal — claude no seu stream, codex no rollout da sua
sessão em `~/.codex/sessions/` (`$CODEX_HOME`), que o orch lê depois de cada
dispatch ao codex — e a página Providers and quota do dashboard e
`orch report usage` as mostram. Escreva `source: provider` sob um provedor no
`budgets.yaml` (ou `orch budget set codex --source provider`) para pausar no
`threshold_pct` dessas janelas; enquanto não houver um relatório vigente, decide
a janela de tokens. `orch budget show` diz, por provedor, qual está decidindo.
O `budgets.yaml` de um projeto novo já controla assim o claude e o codex (85% no
preset padrão, `conservative`); um provedor que chega ao limite é anunciado uma
vez na saída do `orch run`, com o comando `orch budget set` que o aumenta, e
`orch status` mostra quais tarefas esperam e até quando.

**Qual modelo rodou de fato.** `codex exec` não diz; o rollout da sua sessão
diz. O orch registra, por tentativa, o modelo e o esforço com que o codex rodou
(e `default` quando o codex descartou um service tier que o modelo não oferece)
ao lado dos da rota: `orch status --json` mostra isso como `effective`, a
tabela acrescenta `(ran <modelo>)`, `orch metrics` conta as tentativas que
rodaram outra coisa e cada uma grava um evento `model_mismatch`
(`orch events <tarefa>`). O que não foi reportado fica desconhecido.

### Começar sem GitHub

Um repositório ainda sem remote — ou com um remote fora do GitHub, ou uma
máquina onde o `gh` falta ou não tem login — não precisa de pull requests para
levar o trabalho à branch base. Defina `vcs.provider: local` (`orch init`
escreve isso por você nesses casos; `orch start` também, quando o repositório já
tem um commit). Em todo caso o init diz qual modo escolheu: com um remote no
GitHub e o `gh` com login nele, cada tarefa terminada é enviada à sua própria
branch e abre um pull request; senão, é mergeada aqui, e o init diz o motivo e
como mudar (`gh auth login`; para GitLab, `vcs.provider: gitlab` com o glab com
login):

```yaml
dispatch:
  worktree_mode: true
vcs:
  provider: local
```

Cada tarefa continua trabalhando na sua própria branch, no seu próprio
worktree. Quando termina e passa no verify local, o orch **faz o squash merge
dela em `dispatch.base_branch` aqui mesmo** — um commit por tarefa, com o
título que o PR teria — e apaga a branch. As tarefas entram uma de cada vez, e
uma dependente só é despachada quando as dependências já estão na base, então
ela parte do trabalho delas. Nada é enviado com push e o `gh` nunca roda. Uma
tarefa cujo trabalho conflita com a base recebe a base mesclada no seu worktree
e volta ao agente para resolver o conflito, `retry.conflict` vezes; depois é
bloqueada citando os arquivos (o trabalho fica em `orch/<task-id>`). Com o
verify local ligado, uma base que avançou enquanto a tarefa trabalhava é
mesclada no worktree antes do verify (e de novo, repetindo os checks, se
avançar durante ele): o que entra é o que foi verificado. Se a
branch base estiver em checkout com mudanças não commitadas nos mesmos
arquivos, o merge é recusado e a tarefa é bloqueada: faça commit ou stash e
depois `orch task-status <id> todo`.

`orch status` mostra `merged_locally` como último evento da tarefa, o dashboard
diz "Mesclada localmente" onde estaria o link do PR e o recibo da execução
lista os merges. `orch doctor` não pede remote nem `gh`.

**Migrar para o GitHub depois**: crie o repositório, `git remote add origin
<url>`, `git push -u origin main` e defina `vcs.provider: github` (e
`gh auth login`). A partir do próximo `orch run`, cada tarefa abre um PR como
sempre.

### Revisão, testes E2E e os seus próprios hooks

As três primeiras fazem parte da verificação local, a checagem que o orch faz do
trabalho de uma tarefa antes de publicá-lo. Precisa de `verify.enabled: true` (o
que o `orch init` escreve) e `dispatch.worktree_mode: true`. Cada chave está
descrita em [`CONFIG.md`](CONFIG.md#verify--new).

#### Revisão com o Open Code Review (opcional)

Cada tarefa já é revisada por uma IA diferente da que a escreveu. Se preferir,
essa revisão pode ser feita pelo [Open Code Review](https://github.com/alibaba/open-code-review),
um programa livre (`ocr`) que chama um modelo da sua escolha pelo OpenRouter.
Se você não o usar, não perde nada.

**O que sai do seu computador.** Para o provedor (por padrão o OpenRouter),
com a **sua** chave, vão:

- a mudança: os seus arquivos antes e depois da tarefa;
- o título e a descrição da tarefa, a seção dela na spec, o checklist da revisão
  e as regras do seu projeto (os três últimos como estavam antes de a tarefa
  começar, para que uma mudança não escreva as próprias instruções; um caminho
  que você escreveu e que sai do projeto é lido da sua própria pasta, como está
  agora);
- qualquer outro arquivo do projeto que o revisor decida abrir enquanto lê,
  alterado ou não.

**Ficam de fora** da cópia em que ele trabalha: os arquivos de
`guard.protected_paths`, os `.env`, chaves privadas e arquivos de credenciais,
`.gitignore`, `.gitattributes`, a pasta `.opencodereview/` e tudo o que o git
não acompanha. Uma mudança que parece conter um segredo conhecido, ou que toca
um arquivo protegido ou com cara de segredo, não é enviada a ninguém, nem a este
nem a outro revisor, e a tarefa fica marcada como não revisada.

O OpenRouter cobra na sua conta, e esse dinheiro **não** entra no gasto nem nos
orçamentos do orch. Coloque um limite de crédito na chave no OpenRouter antes de
usá-la.

**Para ativar**, nesta ordem:

1. Instale o `ocr` 1.15.1 ou mais novo. No aplicativo de desktop, abra *Ajustes
   > Revisão e hooks* e clique em *Configurar*: com o Homebrew há um botão
   *Instalar*; sem ele, um link para a página de download. À mão: `brew install
   open-code-review`, ou um binário da página de releases do projeto.
2. Dê a ele a sua chave. A mesma tela tem *Configurar a chave*, que abre um
   terminal onde você a digita (o orch nunca a vê), e *Testar a conexão*, que
   envia uma mensagem curta e pode custar uma fração de centavo. À mão:

   ```sh
   mkdir -p -m 700 "$HOME/.orch/ocr"
   OCR_HOME="$HOME/.orch/ocr" ocr config provider
   ```

   É uma configuração do `ocr` que só o orch usa. A chave que você definiu para
   o seu próprio uso do `ocr` não é lida.
3. Diga ao projeto para usá-lo. Nessa mesma tela clique em *Usar neste
   projeto*, digite o *Modelo do OpenRouter* e clique em *Salvar* (*Parar de
   usar* desfaz; nenhum dos dois aprova nada). Ou edite o
   `.orchestrator/config.yaml` do projeto:

   ```yaml
   verify:
     reviewer: ocr
     review_model: deepseek/deepseek-v3.2   # um id de modelo do OpenRouter
   ```

4. Aprove: *Aprovar* nessa tela, ou `orch approve ocr` na pasta do projeto
   (digite `yes`). Até lá nada é enviado. A aprovação é sua e só para aquela
   pasta; outro modelo, provedor ou `origin` pede de novo. Para um projeto em um
   servidor, execute o comando lá.

**O que acontece com o resultado.** Achados críticos ou altos devolvem a
tarefa ao agente. O restante aparece como menor. O OCR não lê todos os arquivos
(os de teste e os tipos que não conhece, por exemplo): o dashboard e o
aplicativo de desktop dizem quantos não leu e os nomeiam. Quando ele pula um
arquivo que alguém precisa ler, como um muito grande, outra IA também revisa a
mudança, e a tela diz qual.

**Quando ele não pode rodar** (não instalado, não aprovado, sem chave, serviço
fora do ar, ou o modelo é o mesmo que escreveu a tarefa), outra IA instalada
entre claude, gemini, codex e opencode, que não seja a que escreveu, revisa no
lugar, e a tarefa diz por que o OCR não rodou. **Isso gasta a sua cota com esse
provedor em cada tarefa** até o OCR voltar a funcionar. Se ninguém puder
revisar, a tarefa não falha, mas fica marcada como não revisada.

O `orch run` e o `orch doctor` avisam antes de gastar qualquer coisa, em
inglês. Uma execução começa com uma destas duas linhas:

```
note: Open Code Review will send this project's code to OpenRouter (model <id>).
note: Open Code Review is not approved for this project on this machine, so it is sent nothing: run `orch approve ocr`.
```

O `orch doctor` avisa em `verify.reviewer` o que falta
e como resolver: sem aprovação, `ocr is not installed`, outro programa chamado
`ocr`, versão antiga ou `no key is set`. Ele não testa se a chave funciona.

#### Testes de ponta a ponta

Um teste de ponta a ponta (E2E) usa o seu aplicativo pronto, como uma pessoa
faria. Sem mais configuração, cada tarefa roda os comandos de `verify.e2e`. Com
`verify.e2e_smoke`, eles rodam conforme o momento:

```yaml
verify:
  e2e_smoke: ["npx playwright test --grep @smoke"]   # alguns testes rápidos
  e2e: ["npx playwright test"]                       # a suíte completa
  e2e_report: e2e-report.json                        # o relatório JSON do Playwright
```

- Ao fechar um **pacote** (o `F1.2` de uma tarefa `F1.2.T3`): os testes smoke.
- Ao fechar uma **fase**: a suíte completa.
- Nas demais tarefas: sem E2E.

Um pacote ou uma fase se fecha com uma *tarefa de fechamento*, que depende de
todas as outras. O `orch validate` avisa sobre cada um que não tem a sua, e
**enquanto faltar alguma numa fase, todas as tarefas dela continuam rodando a
suíte `e2e` completa**. Custa tempo e, quando um teste falha, mais uma
tentativa do agente.

Antes de o código chegar à `main`, rodar a suíte completa é trabalho da **CI do
seu projeto**. O orch não verifica se essa CI existe nem se roda testes E2E.

Se um comando não está instalado, o orch o pula com um aviso, e a tarefa pode
passar sem ele: veja o `orch doctor`. A página Testes do dashboard diz em cada
execução se foram os fluxos smoke ou a suíte completa.

**Quando um agente muda um teste que tinha acabado de falhar** (com
`e2e_smoke` definido), a tarefa para e espera por você, porque um teste editado para passar não prova nada. O motivo
na tarefa nomeia os arquivos. Veja a mudança e então:

- **Aceitar** (no dashboard, no aplicativo de desktop ou com `orch task accept
  --id ID`) se a mudança no teste está certa. Isso não faz merge de nada: a
  tarefa volta para a fila, e o próximo `orch run` verifica o mesmo trabalho sem
  rodar nenhum agente e o publica se passar. O seu sim vale só para o conteúdo
  desses arquivos como você o viu, uma vez.
- **Devolver** se está errada, com uma nota dizendo isso. O agente trabalha de
  novo. Se o teste continuar mudado, a tarefa para outra vez.

O orch não vê tudo: um arquivo auxiliar fora das suas pastas de testes, ou uma
mudança no script que um comando executa, passam despercebidos. Sem
`e2e_report` ele também não sabe quais testes rodaram.

#### O juiz: uma segunda opinião (opcional)

Um modelo de decisão pequeno responde sim ou não sobre cada tarefa concluída: se cada critério escrito foi cumprido, se um teste foi enfraquecido, se a mudança mostra o que o revisor aponta. É **só uma opinião**: não aprova, não bloqueia, não devolve nada e não substitui a revisão.

**Quando roda.** Em cada tentativa, depois que os comandos e os testes E2E da verificação local passam, junto com a revisão e antes do push. Ele não é consultado se uma checagem falha antes.

**Para ligar** (app de desktop, *Ajustes > Juiz*; vem desligado, e a escolha é sua, por pasta de projeto):

1. Em *Configuração do projeto*, deixe ligados **Verificar antes do push** (`verify.enabled`) e **Um worktree por tarefa** (`dispatch.worktree_mode`); sem os dois o juiz nunca roda, e *Ajustes > Juiz* diz qual falta. O segundo muda como o orch trabalha: cada tarefa roda na própria pasta e branch.
2. Escolha onde usar: **OpenRouter** (pede a sua chave do OpenRouter), **TypeSafe** (a sua chave da TypeSafe), **Seu próprio modelo** (o endereço de um servidor que fale o protocolo *System One*; um endpoint de chat comum não serve; chave opcional) ou **9router** (o endereço dele, por padrão `http://localhost:20128`; chave opcional; precisa de uma versão que sirva `/v1/systemone`). O endereço é `https`, ou `http` em `localhost`, no seu computador ou numa rede privada pelo IP (um nome como `x.localhost` exige `https`).
3. Escreva um modelo ou toque numa sugestão, e informe a chave ou o endereço. Trocar um endereço apaga a chave e as aprovações dele.
4. Toque em **Testar com um exemplo**. Não envia nada do seu projeto, e pode custar algo.
5. Ligue o interruptor, leia o que será enviado e toque em **Aprovar**.

**O que é enviado.** O título da tarefa, a mudança (inteira, ou a parte que couber) com os nomes dos arquivos, os critérios escritos da tarefa (a lista *Done when* ou *Critérios de aceitação* da seção da spec ou da descrição) e o título e o arquivo de cada apontamento bloqueante. Vai para o serviço escolhido: pelo OpenRouter também para a empresa do modelo, pelo 9router para o provedor que você conectou lá. Por padrão, para o Jev cada pedido leva cerca de 11.000 tokens (30.000 só na TypeSafe), então uma mudança grande pode ser julgada só em parte.

**O que o impede.** O interruptor desligado, ou falta de aprovação para aquele projeto, endereço e modelo; falta de chave ou endereço quando é preciso; uma mudança que toca um arquivo que parece secreto ou de `guard.protected_paths`, ou que contém um segredo conhecido (nada é enviado; a detecção não pega todos os segredos); um modelo juiz que escreveu a tarefa; um orçamento `judge` acima do teto. Ficam de fora `.env*`, `.gitignore`, `.gitattributes`, `.opencodereview/` e os arquivos com conteúdo binário.

**Custo.** Você paga o serviço; veja o preço na página do modelo no OpenRouter ou na lista de modelos da TypeSafe (com 9router ou seu servidor, o que rodar lá). Uma tentativa envia no máximo `max_requests` pedidos (4). Para reduzir para você, adicione `"limits": {"max_requests": 1}` em `~/.orch/judge.json`, sem mexer no resto. Use uma chave com limite de gasto baixo. O gasto entra no total da tarefa quando o serviço informa o custo (a TypeSafe não informa); uma entrada `judge` no `budgets.yaml` põe um teto.

**Leia as respostas** na página da tarefa. *Revisar* é um critério não cumprido ou um teste enfraquecido; *Tudo certo* o contrário; *Info* um sim ou não sobre o que o revisor aponta; *Não sabe* reúne "não tem certeza" e "não visto". "Parcial" quer dizer que ele viu só uma parte. Um aviso de texto dirigido a uma IA quer dizer: confie menos. *Revisar* também marca o cartão da tarefa. Ajustes diz quantas vezes ele coincidiu com o que aconteceu (revisão bloqueante, CI com falha ou a sua devolução), a partir de 20 tarefas comparadas. Se quase nunca avisa dos problemas, marca trabalho que estava bom ou você não lê, desligue.

**Um projeto em um servidor** é configurado na mesma tela. A chave, a escolha e a aprovação são do usuário do servidor, no `~/.orch` de lá, e o servidor faz o pedido de teste e os da execução. Uma chave vai para o servidor só quando você a digita ali; chave e endereço valem para todos os projetos desse usuário, e quem compartilha o usuário do servidor os compartilha. *Máquina própria* e *9router* em `localhost` são os do servidor, não os do seu Mac. Com um orch mais antigo no servidor, Ajustes mostra os comandos abaixo.

**Terminal** (em um servidor: lá, na pasta do projeto). `orch judge test` e `orch judge status` conferem o resultado.

```sh
orch judge use openrouter          # também: typesafe, own, 9router; --model, --address
orch judge key openrouter          # digitada sem aparecer
orch approve judge                 # digite yes; --revoke remove
orch judge off                     # ou: on
```

**Limites conhecidos.** Pode errar, e um texto dentro da mudança pode influenciá-lo. Uma verificação repetida depois de reiniciar o orch pergunta, e paga, de novo. Sem o sandbox (só Linux), um agente rodando como você poderia ler o arquivo com as suas chaves. O dashboard web e a página do cliente não mostram a opinião. Detalhes: [`CONFIG.md`](CONFIG.md#verifyjudge--new).

#### Comentários em linhas de uma mudança

No aplicativo de desktop, abra as alterações de uma tarefa, clique em *Comentar
esta linha* nas linhas que quiser e depois em *Enviar comentários*. A **mesma
tarefa** é reaberta e o agente recebe os seus comentários no próximo `orch run`.
Vale também para trabalho já mergeado:

- Ainda sem merge: a próxima tentativa continua sobre a branch da tarefa e o PR
  aberto. Aceitar espera esse trabalho ser publicado.
- Já mergeado: a próxima tentativa parte da branch base e adiciona um commit
  novo. Os testes smoke e o veredito final do pacote eram sobre o código antigo:
  **devolva você a tarefa de fechamento dele**.

Um envio aceita até 30 comentários de 1000 caracteres. Uma tarefa em execução
não aceita nenhum (pare-a primeiro), e um comentário com um segredo é recusado.
A aba *Entrega* da página *Qualidade* mostra o que cada pacote entregou:
achados, E2E, custo e o veredito do agente de fechamento.

#### Os seus próprios hooks

Um hook executa um comando seu quando algo acontece, por exemplo para avisar que
uma tarefa precisa de você. Os hooks ficam só no **seu**
`~/.orch/hooks.yaml`; um projeto não pode trazer os dele.

```yaml
hooks:
  - events: [needs_attention, run_ended]
    command: ["/usr/local/bin/my-notify", "--quiet"]
```

O comando leva o caminho completo e roda sem shell. Os eventos são
`needs_attention`, `agent_cut`, `task_handed_over`, `server_down`,
`server_back` e `run_ended`.

Um hook novo ou alterado **não roda até você aprovar**: `orch approve hooks`
(digite `yes`), ou *Ajustes > Revisão e hooks* no aplicativo de desktop. Leia o
que aparece: o comando roda como você, com o seu ambiente, segredos incluídos.
O orch não envia código, títulos nem notas para ele, só qual evento aconteceu e
sobre o quê. Se ele não puder rodar, o `orch run` diz quantos hooks estão
esperando, e o último resultado de cada um aparece nessa tela e fica em
`~/.orch/hooks-status.json`. Um arquivo de hooks que outros possam escrever, ou
que não seja um YAML válido, é ignorado com um aviso. Veja
[`CONFIG.md`](CONFIG.md#hooksyaml).

Essas aprovações evitam acidentes e a configuração de um projeto clonado. Não
impedem um agente hostil rodando com o seu próprio usuário.

---

## 6. Abrir o dashboard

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
# Tudo, para você
orch dashboard

# Um projeto sintético com histórico realista, para explorar primeiro
# (nada é despachado; os dados são apagados quando você o para)
orch dashboard --demo

# A última execução concluída em Markdown, para colar num PR ou num chat: tarefas
# feitas e bloqueadas, tempo real e dos agentes, gasto por provedor, PRs (--json para scripts)
orch report receipt

# A mesma execução em palavras simples: o que foi construído, por que cada tarefa
# bloqueada parou e os próximos passos com o comando de cada um (o orch run imprime isso ao terminar)
orch report summary

# Um link para passar a um cliente, por um túnel rápido da Cloudflare (precisa de
# `tunnel: enabled: true` no config.yaml e do cloudflared no PATH — a página
# Share mostra como instalar). Imprime o link da página do cliente, com
# o token que toda requisição pelo túnel exige; Ctrl+C o revoga.
# A página Share também pode compartilhar pelo Tailscale (serve ou Funnel).
orch dashboard --tunnel
```

O dashboard tem quatro destinos, mais o **System** (ferramentas, provedores e
cota, skills, knowledge, findings, configurações) à parte. **Now** é a primeira tela: a
execução, cada agente trabalhando com seu relógio correndo, as tarefas
bloqueadas e as que esperam uma janela de orçamento (com o comando
que desbloqueia cada uma e, nesta máquina, os botões que fazem isso), as fases e a
janela de orçamento; depois que uma execução termina, o recibo dela com a
execução em palavras simples embaixo — por que cada tarefa bloqueada parou e os
próximos passos com seus comandos. **Work** reúne List, Kanban, Graph, Phases e
Pace como abas que compartilham os mesmos filtros na URL; **Usage** reúne tokens
e gasto por modelo, tarefa e tentativa, e o orçamento; **Delivery** reúne a
página do cliente, o resumo para o cliente, CI, Tests (cada execução
E2E que o verify local fez, com o que um teste que falhou deixou: erro, passo,
captura de tela, vídeo, trace) e Share (um túnel rápido da Cloudflare ou o Tailscale). **Logs** abre como um painel
sobre qualquer página. Os endereços antigos (`/kanban`, `/budget`, `/tunnel`…)
redirecionam para o novo lugar. **⌘K** (Ctrl+K) busca páginas, tarefas e
filtros e copia comandos da CLI; `g` e depois `n`/`w`/`c`/`d` troca de destino,
`/` busca na lista de tarefas e `?` lista todos os atalhos. A página de uma
tarefa mostra a descrição como Markdown: código inline, e blocos cercados com a
linguagem, cores de sintaxe e um botão de copiar (Editar continua mostrando o
texto cru).

A aba **Alterações** dela é a revisão: o que a branch `orch/<id>` da tarefa
mudou em relação à base (`git diff --merge-base`), como lista de arquivos com
contagens +/− e hunks com cores de sintaxe — um arquivo com mais de 400 linhas
alteradas abre recolhido. Ao lado, cada vez que o verify local devolveu o
trabalho, e os achados da revisão sob o `arquivo:linha` que citam. O operador
local age dali: **Aceitar** faz o squash merge do PR da tarefa
(`orch task accept`), **Devolver** reabre a tarefa com a sua nota para o agente
(`orch task note --retry`), **Bloquear** a segura com a nota como motivo. No
modo local (`vcs.provider: local`) não há PR: Aceitar faz commit do que a
tarefa deixou no seu worktree e o squash merge de `orch/<id>` na base aqui,
como a execução faz, e depois marca a tarefa como concluída; se o trabalho
conflita com a base nada muda e o erro cita os arquivos, para você devolvê-la.
Aceitar não faz merge enquanto o agente da tarefa ainda está rodando,
nem do que não consegue explicar: no modo local, trabalho em
que o guard anterior ao PR encontra algo marcado como `block`; com uma forja,
uma branch com commits que o PR não tem, ou um PR cujo head não pode ser lido.
A tarefa fica concluída só quando o merge aconteceu, não quando apenas entrou
na fila.
Uma sessão de cliente não vê a aba a menos que `api_task_diff` esteja em
`dashboard.stakeholder_routes`.

Quando um agente precisa de uma decisão que só você pode tomar (uma escolha
de produto, duas specs que se contradizem), ele pergunta em
vez de adivinhar: a ferramenta MCP `orch_ask` bloqueia a tarefa com a pergunta
e as opções. O bloqueio chega aos seus canais de notificação e o resumo do run
cita `orch task answer --id ID`. Esse comando mostra a pergunta com as opções
numeradas; você responde com `--option N` ou com as suas palavras, ou pela
página da tarefa, onde a pergunta aparece com um botão por opção. A tarefa
volta para todo e a próxima tentativa lê a pergunta e a sua resposta em
"Operator notes". Nunca use isso para um segredo: perguntas e respostas ficam
nas notas da tarefa e são enviadas ao modelo, então o orch recusa uma que
pareça uma chave ou um token; coloque o segredo onde o projeto o lê. O cliente
nunca vê a pergunta, só que a tarefa espera a equipe.

**Sistema › Conhecimento** lista as lições do projeto (`.orch/knowledge/`) com
área, origem, tarefa e data, filtra por área e origem e busca do mesmo jeito
que a ferramenta MCP `orch_knowledge_search`. Por lição mostra quantos prompts
de dispatch a levaram e, das tarefas a que eles serviam que estão concluídas,
quantas terminaram de primeira — uma lição que nenhum prompt usou, ou cujas
tarefas ainda precisaram de novas tentativas, é uma para editar ou apagar. O
operador local adiciona, edita e apaga lições ali com a mesma função de
`orch knowledge add` / `rm`; cada mudança vira um evento `knowledge_edited`, e
o commit do arquivo é seu. **Curar agora** roda
`orch knowledge curate` (#452): um diálogo mostra o que a curadoria faria e
quanto custaria, e **Confirmar** despacha sua única tarefa em segundo plano; a
página então aponta para essa tarefa, que a execução mostra como qualquer
outra. Uma curadoria por vez. Uma sessão de cliente nunca vê a página.

O dashboard está em inglês, espanhol e português (Brasil). Ele começa no idioma
do seu navegador e, se não houver, em inglês; o botão de idioma no rodapé da
barra lateral (ou ⌘K → *Mudar idioma*) troca o idioma e este navegador lembra a
escolha. `dashboard.language` no `config.yaml` é outra configuração: escolhe o
que o **cliente** lê (página do cliente, resumo executivo, PDF), não as telas
do operador. Comandos, flags e chaves de config ficam em inglês.

`--profile operator` (o padrão) mostra tudo: tarefas, gasto por modelo, logs.
`--profile stakeholder` — o perfil do cliente; o nome é um alias de config —
protege cada rota de dados atrás do `--token` e de uma allow-list de rotas
seguras para o cliente — sem linhas de log, sem prompts, sem detalhamento de
custo por modelo a menos que `dashboard.show_spend_to_stakeholder` esteja
ativo. Veja [`DASHBOARD-PROFILES.md`](DASHBOARD-PROFILES.md) para o modelo de
acesso completo e [`DELIVERING-TO-STAKEHOLDERS.md`](DELIVERING-TO-STAKEHOLDERS.md)
para o passo a passo voltado ao cliente (resumo executivo, linha do tempo de
fases, ETA, bloqueios).

---

## 7. Inspecionar uma execução: status, tasks, events, logs

```bash
# Resumo em uma tela: tarefas por status, gasto, últimos eventos, resumo da execução
orch status

# Todas as tarefas com status/roteamento/deps, filtrável
orch tasks --status todo,in-progress
orch tasks --only 'F1.*'

# Histórico de eventos de uma tarefa
orch events F1.1.T2 --tail 50

# O log bruto do agente dessa tarefa
orch logs F1.1.T2 --tail 200
```

Os quatro aceitam `--json` (exceto `logs`, que também nunca teve isso no
Python) para scripts, e compartilham as flags de projeto
(`--project-root`/`--project-id`/`--config`).

Para acompanhar uma execução em vez de tirar fotos, `orch tui` mantém essa
mesma visão ao vivo no terminal: a tabela de tarefas com o tempo decorrido de
cada uma, o progresso por fase, o gasto por provedor e o log da tarefa
selecionada como passos. `↑`/`↓` (ou `j`/`k`) escolhem uma tarefa, `f` alterna
o filtro de status, `q` sai. Só lê, então roda ao lado de `orch run` em outro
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

## 8. Corrigir coisas à mão: task set, task-status, reset

```bash
# Mudar o status de uma tarefa diretamente (transições ilegais saem com exit 3)
orch task-status F1.1.T5 todo --note "re-queued after manual fix"

# A mesma coisa, pela superfície mais nova `task set`. Não há flag de
# milestone: um milestone é uma fase, e a fase de uma tarefa fica no tasks.json
orch task set --id F1.1.T5 --status todo

# Rotear uma tarefa para outro modelo: uma chave do model_router.yaml, escrita no tasks.json
orch task set --id F1.1.T5 --model codex/gpt-5.4

# Ver quais tarefas in-progress parecem travadas, sem mexer em nada
orch reset

# Reverter de fato para todo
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

`reset` lê o status **real** de runtime a partir do backend de estado, não o
campo `status` próprio (possivelmente desatualizado) do `tasks.json` — uma
diferença deliberada em relação ao Python, documentada em [`CLI.md`](CLI.md).

---

## 9. O roteador de modelos

`model_router.yaml` mapeia o modelo declarado de uma tarefa para uma CLI de
backend, seu nome `cli_model` e um tier de custo.

**Usar várias IAs.** O `"model"` de uma tarefa no `tasks.json` é uma chave do
`model_router.yaml`, e essa entrada nomeia a CLI que a executa. Três
tarefas, três CLIs:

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

`orch router validate` verifica que cada tarefa resolve para uma entrada, e
`orch doctor` que cada CLI nomeada por essas entradas está instalada.

**Esforço de raciocínio.** O `effort:` de uma rota define quanto a CLI dela
pensa. `low`, `medium` e `high` valem em todos os backends (codex, agy e muse
os repassam). As rotas de codex aceitam também os níveis acima — `xhigh`,
`max`, `ultra` — que o catálogo de modelos do codex
(`~/.codex/models_cache.json`, escrito pelo próprio codex) lista para esse
modelo; sem o catálogo, ou com um nível que o modelo não lista, `orch
validate` falha e nomeia os níveis que esse modelo aceita. A matriz completa
está em `docs/CONFIG.md`.

```yaml
codex/gpt-6-astra:
  backend: codex
  cli_model: gpt-6-astra
  tier: premium
  effort: xhigh
```

**Failover quando um provedor fica sem cota.** Por padrão uma tarefa com rate
limit espera `retry.rate_limit` e tenta a mesma CLI de novo. Dê à rota dela uma
lista `failover:` de outras chaves de rota e a nova tentativa vai na hora para
a primeira cujo provedor ainda tem cota, no mesmo worktree, então o trabalho
feito até ali é mantido. O aviso do próprio claude de que a janela esgotou
também conta. O orch lembra o provedor esgotado até o reset dele (a hora que o
claude informa, senão o backoff de rate limit), e as tarefas seguintes da
execução nessa rota vão direto para o failover. Gasto, eventos e dashboard
mostram o backend que realmente rodou. Uma chave que não é rota faz
`orch validate` falhar.

```yaml
claude/sonnet:
  backend: claude
  cli_model: sonnet
  tier: standard
  failover: [codex/gpt-5.4, gemini/gemini-2.5-flash]
```

**Tarefas pequenas.** Uma rota com `task_size: small` é para tarefas pequenas.
Serve para um modelo que executa uma tarefa bem definida e não planeja, como
um de pesos abertos. Nessa rota, o `orch validate` imprime conselhos para cada tarefa que
cita mais de 3 arquivos ou tem estimativa acima de 1 h, e a tarefa roda mesmo
assim. O prompt de uma tarefa pequena leva a seção dela da spec inteira, até
8.000 caracteres, e diz ao agente para não abrir o arquivo. Uma seção maior
fica no arquivo, e o agente é instruído a ler só essa seção. A CLI inicia com
as skills desligadas onde pode: pi, codex, opencode e claude desligam todas;
muse desliga só as que pega de outras CLIs; gemini, agy e acp não têm um
interruptor que o orch consiga usar. Uma tarefa que precisa de uma skill do
projeto vai para uma rota sem `task_size`. A tabela completa está em
[`CONFIG.md`](CONFIG.md#model_routeryaml--the-routes).

```yaml
pi/qwen:
  backend: pi
  cli_model: ollama/qwen3-coder   # um que `pi --list-models` mostra
  tier: cheap
  task_size: small
```

**Quando o servidor do modelo está desligado.** Um servidor que não responde
não é uma falha da tarefa. O `orch run` pergunta a ele antes de despachar;
enquanto não responde, as tarefas das rotas dele esperam, não gastam tentativas
e não vão para outra rota, as outras rotas seguem, e você recebe uma
notificação. Quando ele volta a responder, elas são despachadas, com outra
notificação. Uma tentativa que morre por causa do servidor também não conta
contra a tarefa. Você liga o servidor, ou corrige a chave dele; no orch não há
nada a fazer. O endereço é o `server:` da rota; uma rota `pi` sem ele o pega do
`models.json` do pi, e o orch lê ali o endereço, nunca a chave. `server: none`
desliga a checagem.

**Quando um modelo pequeno não dá conta da tarefa.** Ele tem duas tentativas
que contam (uma verificação local que falha ou uma tentativa que falhou), e
depois a tarefa passa para uma rota mais forte. Um timeout a passa na hora; um
limite de uso ou um erro de permissão não. O destino é o `escalation_model` da
rota, senão `supervision.handover_to`, senão uma rota de Claude Sonnet, senão
uma de Codex. Sem nenhuma delas a tarefa fica bloqueada, e a mensagem diz qual
das duas chaves configurar. O próximo agente trabalha sobre o que o anterior
deixou. A tarefa fica na rota nova, mesmo depois de reiniciar ou de voltar para
`todo`. Uma execução repassa no máximo 3 tarefas (`supervision.max_handovers`;
0 é sem limite): a seguinte fica bloqueada, nada mais começa, os agentes em
andamento terminam, a execução acaba `stuck` e você é avisado. Um novo
`orch run` conta do zero.

```yaml
# config.yaml
supervision:
  handover_to: [claude/sonnet, codex/gpt-5.4]
```

**Devolver uma tarefa à rota dela.** Edite o modelo dela, com a chave da rota
pequena mesmo que o `tasks.json` ainda a cite:

```bash
orch task edit --id F1.T3 --model pi/qwen
```

**Um agente travado.** Um agente está travado quando não dá sinal de vida por
`watch.stall_after_s` (10 minutos por padrão), ou está em loop: faz a mesma
chamada 5 vezes sem que nenhum arquivo do worktree dele mude entre elas. Rodar
os testes, editar e rodar de novo não é loop.

- Numa rota pequena o orch para esse agente e repassa a tarefa, guardando o
  trabalho dele. Seu webhook recebe `task F1.T3 goes from pi/qwen to
  claude/sonnet: it went silent after 12m0s` (ou `it was repeating the same
  call`) no lugar de "looks stuck", e `orch events F1.T3` mostra `cut by orch: …`
  com o que o agente estava fazendo.
- O orch não para um agente antes de o modelo dele ter escrito algo, nem por
  silêncio com `watch.liveness: false`. Numa rota com `server` próprio (um
  modelo local calcula lá, então o agente parece parado) ele espera o dobro de
  `stall_after_s`. Nos dois casos o timeout ainda encerra a tentativa.
- Um agente cujo comando só espera (ssh, um contêiner, um job remoto, um
  download fora do worktree dele) parece em silêncio e é cortado: num projeto
  assim, aumente `watch.stall_after_s` ou desligue `cut_stuck_small`.
- A tarefa fica bloqueada, dizendo por quê, quando não há rota para onde
  passar, quando o limite de repasses foi atingido, ou quando o trabalho não
  pode ser commitado (o agente deixou um merge dele pela metade; o worktree é
  mantido).
- Uma tarefa marcada como feita ou bloqueada enquanto o agente rodava fica
  assim, e uma cujo servidor de modelos está desligado espera por ele.
- Em qualquer outra rota o orch só avisa. Para que nas pequenas também só
  avise, use `supervision.cut_stuck_small: false`; com `watch.enabled: false` o
  orch nem avisa nem para.

**Timeouts e CI vermelho.** Um timeout não é repetido a menos que você escreva
`retry.timeout.max_attempts` (o primeiro despacho conta).

- Um PR com o CI vermelho volta para o agente com os logs da falha, uma vez por
  padrão. `retry.ci_failed.max_attempts` diz quantas vezes; sem escrever, quem
  diz é `vcs.ci_max_retries`. Com `ci_failed.max_attempts: 0` nada volta, já
  `ci_max_retries: 0` ainda significa uma vez.
- Se depois disso continua vermelho, a tarefa fica bloqueada. Numa rota pequena,
  em vez disso ela é repassada, no mesmo PR e com os logs do CI, e a rota mais
  forte tem o mesmo número de tentativas. Com limite 0 ela fica bloqueada, sem
  repasse.
- Um PR em conflito com a base não é motivo de repasse: a tarefa continua na
  rota dela.
- Um PR vermelho ou em conflito que não pode voltar para o agente fica
  bloqueado, assim não segura a execução aberta.

**Esperar em vez de olhar.** O `orch wait` retorna quando algo precisa da sua
atenção ou a execução termina, assim um script ou um agente de chat não precisa
ficar consultando:

```bash
orch run > run.log 2>&1 &
orch wait --json
```

Ele sai com `0` quando a execução terminou sem nada a fazer, `3` quando algo
precisa de atenção (uma pergunta, uma tarefa bloqueada, um servidor desligado,
um agente travado), `4` quando a execução terminou de outra forma e `5` quando o
`--timeout` passou. Para esperar de novo, passe o `at` do último resultado como
`--since`, senão ele volta na hora com o mesmo item. Todas as opções e os
códigos de saída estão em [`CLI.md`](CLI.md).

```bash
# Toda task.model resolve para uma entrada do router?
orch router validate

# Adicionar entradas inferidas para o que não estiver roteado, num tier dado
orch router add-missing --tier standard
orch router add-missing --yes   # pula o prompt de confirmação
```

```bash
$ orch router --help
Inspect and maintain model_router.yaml

Available Commands:
  add-missing Append inferred model_router.yaml entries for every unrouted task model
  validate    Check that every task.model resolves to a model_router.yaml entry
```

`add-missing` mostra o plano e pergunta `y/N` antes de escrever, igual ao
Python — `--yes` é como um script pula o prompt (nunca por detecção de
TTY: uma execução sem supervisão com `--mode auto` não pode pausar em silêncio
esperando stdin).

---

## 10. Inspecionar a config

```bash
orch config show
```

Imprime a config efetiva — padrões combinados com `config.yaml` e quaisquer
overrides — seguida de onde veio cada valor, e quaisquer chaves no seu
`config.yaml` que o orch não reconhece (uma boa forma de pegar uma chave
digitada errada que não faz nada em silêncio). Referência completa de chaves:
[`CONFIG.md`](CONFIG.md).

```bash
$ orch config --help
Config helpers

Available Commands:
  show        Print the effective config, merged with defaults, and where each value came from
```

---

## 11. MCP — deixar um agente controlar o orch diretamente

```bash
$ orch mcp --help
Serve orch's state to an MCP-capable agent over stdio.

Its tools read the project's tasks, run, budget, events and lessons;
report a task done or blocked, or ask the operator; and steer a task
on the operator's behalf. docs/MCP.md lists each one.

Speaks JSON-RPC on stdin/stdout; run it from an MCP client, not
from a terminal. See docs/MCP.md.
```

`orch init` já escreveu um `.mcp.json` apontando para `orch mcp` — um
agente compatível com MCP (Claude Code incluído) o pega automaticamente na
raiz do projeto. Não há equivalente em Python; veja [`MCP.md`](MCP.md)
para a lista completa de ferramentas e o formato do erro de transição ilegal
(ele cita cada status para o qual a tarefa pode passar em seguida, já que
quem chama é um modelo que pode tentar de novo).

---

## 12. Instalar as skills do orch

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
orch install-skills                          # em ~/.claude/skills, --all
orch install-skills --target codex --target opencode
orch install-skills --dry-run                # preview primeiro
```

`--target claude` escreve diretórios de skills reais em `~/.claude/skills`.
`--target codex` escreve os mesmos diretórios na pasta de skills do codex,
`$CODEX_HOME/skills` (`~/.codex/skills` quando `CODEX_HOME` não está
definido), que o codex descobre sozinho. `opencode` recebe em vez disso uma
seção claramente delimitada, substituível de forma idempotente, no fim do
`AGENTS.md` do projeto; `cursor` recebe um arquivo
`.cursor/rules/<name>.mdc`. Nove skills vêm embutidas no binário: `orch-tdd`,
como um agente trabalha uma tarefa com os testes primeiro (vermelho, verde,
limpo); `orch-e2e`, como um agente explora um app rodando num navegador e
deixa specs do Playwright; e `orch`, o manual de operação
para um agente trabalhando dentro de um projeto, e o pipeline de planejamento —
`orch-plan` executa `orch-prd` (ideia → `docs/prd/`), `orch-arch`
(→ `docs/arch/`), `orch-spec` (→ `specs/`, no formato exato que
`orch atomize` lê) e `orch-tasks` (→ `tasks.json` via
`orch atomize --apply`), parando para você depois de cada documento e antes
de aplicar qualquer coisa. Num repositório que já tem código, o `orch-plan`
executa antes o `orch-discover` (→ `docs/arch/000-discovery.md`): o que o
código é, cada afirmação citando seu arquivo, com os segredos versionados, os
efeitos colaterais ao subir e as perguntas para o cliente, e depois propõe
`gate.critical_paths`, `guard.protected_paths`, regras e `verify.commands`,
aplicando só as que você confirmar. A página Sistema › Skills do dashboard tem
uma aba **Como funciona** que percorre esses passos — cada skill, o que lê e o
que escreve, o comando que a inicia — e marca as que nenhuma CLI tem instaladas
ainda.

---

## 13. Quando algo falha

### Rode `orch doctor` primeiro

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

Verifica: CLIs de provedor referenciadas por `tasks.json`+`model_router.yaml`
que estão de fato no `PATH`, completude do roteamento, sanidade do preset de
orçamento, worktrees de git órfãos, prontidão do VCS (repo/remote/auth), se
`.mcp.json` existe, e saúde do SQLite. Mesma convenção de exit code que
`validate`: `0` limpo, `1` só avisos, `2` pelo menos um erro.

O login de cada CLI é verificado onde a CLI pode dizê-lo de graça:
`claude auth status`, `codex login status` e `opencode auth list` leem as
credenciais locais (sem gastar tokens nem chamar um modelo), e sem login é um
erro que nomeia o comando de login. gemini, agy, muse e pi não têm esse
comando: a linha `backend.<cli>.auth` é um `skip` que diz que o login não foi
verificado e como verificá-lo à mão — faça isso antes do primeiro `orch run`.

Ele também é um **relatório de prontidão**, em cinco seções — Config (config,
router, tasks.json, modelos), Backends, Tasks, Permissions, Environment — e
termina com um veredito: ``Ready to `orch run`.`` ou a primeira coisa no
caminho. Tasks diz quais tarefas o `orch run` despacharia agora e lista as
tarefas em `backlog` com as dependências concluídas, com
`orch task-status <id> todo` para cada uma. Permissions tem um check
`<cli>.permissions` por CLI que o projeto usa: se o agente dela consegue
reportar uma tarefa como concluída (as regras do claude e do agy, o `--add-dir`
com que o codex recebe o diretório de estado). `orch doctor --json` traz a
`section` de cada check e o `verdict`.

### Tarefa bloqueada

1. `orch logs <task-id> --tail 100` — leia a saída do próprio agente
2. `orch events <task-id>` — veja o que o próprio orch registrou (dispatch,
   fail, retry, budget_pause…)
3. Corrija o spec ou o código à mão
4. `orch task-status <task-id> todo --note "..."` para colocá-la de volta na fila
5. `orch run` de novo — ele só pega tarefas em `todo`

### `orch` não inicia — exit 1, erro de layout de projeto

`tasks.json` ou `.orchestrator/config.yaml` está faltando ou ilegível.
`orch init --force` se é para ser um projeto real, ou veja as entradas
`config.parse`/`router.parse` de `orch doctor --json` para o próprio erro de
parsing.

### `orch validate` / `orch doctor` saem com exit 2

Pelo menos um achado de severidade erro — leia a saída para humanos (ou
`--json`) para ver qual check falhou e por quê; os dois comandos imprimem
todos os checks que rodaram, não só os que falharam.

### Uma transição de status ilegal — exit 3

`task-status`/`task set --status` recusam uma transição que a máquina de
estados não permite (ex.: `done` → `todo` direto). O erro cita o status atual
da tarefa.

---

## 14. Atualizar o orch

```bash
# Rode o instalador de novo — ele sempre busca o último release v* (sem -py)
curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh

# ou: orch upgrade

# Verifique
orch --version
```

Os dois perguntam ao GitHub qual é o último release, e o GitHub permite 60
consultas por hora sem conta, contadas por conexão de internet: todas as
máquinas da sua rede dividem essas consultas. Quando acabam, `orch upgrade` diz
a que horas o limite se renova. Indicando a versão, não há consulta:

```bash
curl -fsSL https://raw.githubusercontent.com/Guria-Studio/orch/main/scripts/install.sh | sh -s -- vX.Y.Z   # uma versão da página de Releases
```

Uma cópia instalada pelo app de desktop (em `~/.orch/bin/`) é atualizada pelo
app, não pelo `orch upgrade`: atualize o app no seu computador e depois conecte-se
a essa máquina por ele.

**O app de Mac se atualiza sozinho.** Cerca de uma vez por dia ele procura um
release novo. Baixa a versão mais nova em segundo plano, confere e instala
quando você sai do app. Fechar a janela não é sair. Encerrar a sessão, reiniciar
ou desligar o Mac não instala nada: a atualização espera a próxima vez que você
sair. O app precisa estar numa pasta que o seu usuário possa alterar, como
Aplicativos, e não rodar a partir da imagem de disco. Para desligar, use
*Ajustes > Geral > Atualizações > Baixar atualizações automaticamente*: aí nada
é baixado nem instalado até você pedir. *Procurar atualizações*, no mesmo lugar,
desliga também a procura. A v0.42.0 é a última versão que você instala à mão:
baixe o DMG dela na página de Releases e arraste o orch para Aplicativos.

Atualizar o binário nunca mexe no `.orchestrator/config.yaml`,
`model_router.yaml` ou `budgets.yaml` próprios de um projeto — se você
quer levar um padrão novo para um projeto existente, rode `orch init --force`
lá e compare o diff antes de fazer commit (ele sobrescreve os ajustes próprios
do projeto, então não faça isso às cegas).

---

## 15. Funcionalidades por camada

Cada comando do orch, agrupado por quem precisa dele e para quê. O núcleo é o
caminho que este manual percorre; as outras camadas estão aí para quando você
precisar, e nenhuma é necessária para começar. O [`CLI.md`](CLI.md) tem todas
as flags.

**Núcleo — agentes como equipe, uma página para o seu cliente**

| Comando | Para que serve |
|---|---|
| `orch start "ideia"` | O primeiro comando: configura o projeto, planeja a ideia com o claude ou o codex, estima e roda as primeiras tarefas ([§2](#2-criar-um-projeto-novo)). |
| `orch run` | Despacha cada tarefa pronta para o seu agente em paralelo, cada uma no seu worktree e no seu PR, verificada antes do push e com o CI acompanhado ([§5](#5-run--despachar-tarefas-para-os-agentes-de-ia)). |
| `orch dashboard` | A sua tela: os agentes trabalhando, o que precisa de você, o diff de cada tarefa para aceitar ou devolver, e o botão Share para um link ao vivo para o cliente ([§6](#6-abrir-o-dashboard)). |
| `orch publish` | Escreve a página do cliente como site estático, numa pasta ou num branch `gh-pages` (`--watch` a mantém atualizada). |
| A página do cliente | O que o seu cliente abre: progresso por fase, bloqueios em palavras simples, a data estimada de entrega. Ao vivo atrás de um token, ou publicada. |

**Agências — vários clientes ao mesmo tempo**

| Comando | Para que serve |
|---|---|
| `orch dashboard --portfolio "$HOME/clients/*"` | Todos os projetos dos seus clientes num só dashboard, para ver qual precisa de você sem trocar de pasta. |
| `orch cloud setup` + `orch publish --to cloud` | Hospeda a página de cada cliente num Cloudflare Worker da sua própria conta, com um link estável que funciona com a sua máquina desligada ([`CLOUD.md`](CLOUD.md)). |
| `orch report pdf` | A página do cliente como um PDF A4 de uma página, para anexar a um e-mail ou a uma fatura. |
| `orch notify digest` | O resumo executivo e o progresso de cada fase, impresso ou enviado ao Slack/Discord (`--send`); coloque no cron para um relatório semanal. |
| `presentation.branding` | O nome, o logo e a cor da sua agência na página do cliente e no PDF em vez dos do orch ([`CONFIG.md`](CONFIG.md)). |

**Integrações — as ferramentas que o seu cliente já usa**

| Comando | Para que serve |
|---|---|
| `orch sync issues` | Transforma as issues do GitHub etiquetadas do cliente em tarefas (`gh-<número>`), adicionando a cada execução só o que é novo. |
| `orch atomize --from-issues label:orch --model M` | Transforma cada issue aberta do GitHub que bate com a busca em um spec (`specs/issue-<n>-<slug>.md`) e suas tarefas; mostra a prévia e com `--apply` escreve. Uma segunda execução não importa nada duas vezes. O PR da tarefa fecha a issue no merge (`Closes`); com `vcs.provider: local` o orch a fecha com um comentário quando a última tarefa chega à base. |
| `orch atomize --from spec-kit --model M` (ou `--from openspec`) | Transforma o `specs/<feature>/tasks.md` de cada feature do spec-kit (ou o `openspec/changes/<change>/tasks.md` de cada change do OpenSpec) em um spec, `specs/speckit-<feature>.md` / `specs/openspec-<change>.md`, e suas tarefas: as fases, os grupos `[P]` e os `depends on` viram dependências, e as tarefas marcadas ficam de fora. Mostra a prévia e com `--apply` escreve; uma segunda execução com o `tasks.md` igual não muda nada ([`SPEC-IMPORT.md`](SPEC-IMPORT.md)). |
| `orch export clickup` | Espelha o plano numa Folder do ClickUp para um cliente que acompanha o trabalho lá; rodando de novo, os status acompanham. |
| `orch export multica` | Cria o plano como issues do Multica, um pai por fase. |
| `orch ci setup` / `ci review` / `ci usage` | Escreve o pipeline de CI que o repositório pede, roda uma revisão com IA de cada PR dentro do CI e soma os minutos de Actions cobrados. |
| `orch mcp` | Deixa um agente compatível com MCP ler e mover as tarefas do orch como ferramentas ([§11](#11-mcp--deixar-um-agente-controlar-o-orch-diretamente)). |

**Avançado — ajuste e reparo**

| Comando | Para que serve |
|---|---|
| `orch bench` | Roda o mesmo projeto com cada provedor e compara tarefas concluídas, tempo e gasto (agentes reais, com teto em `--max-usd`). |
| `orch router suggest` / `router refresh` | Qual rota funcionou para que tipo de tarefa, com sugestões mais baratas ou mais fortes; rotas para os modelos que as suas CLIs ganharam ([§9](#9-o-roteador-de-modelos)). |
| `orch knowledge curate` / `knowledge stats` | Junta e poda as lições que os agentes escreveram, como um PR; mede o sucesso na primeira tentativa antes e desde a primeira lição. |
| `orch provider disable` / `enable` | Pausa um provedor enquanto ele falha; as tarefas dele esperam em vez de falhar. |
| `orch budget set` | Muda o orçamento de tokens, a janela, o limite ou a fonte (`tokens` / `provider`) de um provedor sem editar YAML. |
| `orch budget show` | A janela de cada provedor, o que a decide (os tokens deste projeto ou a cota reportada do plano) e quando ela reinicia. |
| `orch task salvage` | Aceita o trabalho que uma tentativa anterior commitou mas nunca publicou, sem rodar o agente de novo. |
| `orch reset` | Encontra tarefas presas em andamento depois de uma queda, e as recoloca na fila com `--requeue` ([§8](#8-corrigir-coisas-à-mão-task-set-task-status-reset)). |
| `orch dashboard token` | Rotaciona ou inspeciona o token que um link de cliente exige. |
| `orch config show` / `set` / `unset` | A config efetiva e de onde vem cada valor; edita chaves mantendo os comentários do arquivo ([§10](#10-inspecionar-a-config)). |
| `orch findings` | A fila de relatórios de bugs que os agentes escreveram sobre o próprio orch; leia cada um e envie ou descarte. |
| `orch upgrade` | Instala a última versão sobre este binário, verificada por checksum ([§14](#14-atualizar-o-orch)). |
| `orch claude-permissions` / `agy-permissions` | Adiciona as regras de que essas CLIs precisam para que os seus agentes possam reportar uma tarefa como concluída; a do claude, também as dos programas que os checks do projeto rodam. |

---

## Python legacy

O `orch` anterior à reescrita — o dashboard em FastAPI, `pipx install orch`, o
histórico completo de sprints que este binário em Go está substituindo
funcionalidade por funcionalidade — está congelado na branch `python-legacy`,
com a tag **`v0.11.0-py`**. Ele ainda instala e roda exatamente como
documentado no manual próprio dessa tag:

```bash
git checkout v0.11.0-py
pipx install .
```

ou

```bash
pipx install git+https://github.com/Guria-Studio/orch.git@v0.11.0-py
```

Essa linha não recebe funcionalidades novas — só o binário em Go avança. Veja
[`RELEASING.md`](RELEASING.md) para entender por que as duas linhas
compartilham o mesmo namespace de tags, separadas por um sufixo `-py` em vez
de um prefixo de branch separado.

---

## Referências

- Referência completa de flags da CLI, notas de paridade com o Python: [`CLI.md`](CLI.md)
- Chaves de config: [`CONFIG.md`](CONFIG.md)
- Formato markdown dos specs: [`SPEC-FORMAT.md`](SPEC-FORMAT.md)
- Servidor / ferramentas MCP: [`MCP.md`](MCP.md)
- Modelo de acesso do dashboard: [`DASHBOARD-PROFILES.md`](DASHBOARD-PROFILES.md)
- Compartilhar a página do cliente: [`DELIVERING-TO-STAKEHOLDERS.md`](DELIVERING-TO-STAKEHOLDERS.md)
- Processo de release / esquema de tags: [`RELEASING.md`](RELEASING.md)

## Feedback

Este manual é um documento vivo, atualizado no mesmo PR que adiciona um
subcomando novo. Se você encontrar um caso que não está coberto, abra uma
issue em <https://github.com/Guria-Studio/orch/issues> ou envie um PR com a
seção que falta.
