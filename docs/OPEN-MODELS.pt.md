# Modelos abertos com o orch

O orch é um programa que pega uma lista de tarefas e entrega cada uma a um
programa de IA para programar que está no seu computador. Este guia trata de
deixar um modelo aberto, mais barato, fazer as tarefas pequenas. Você não
precisa ter usado o orch antes.

Para instalar o orch e saber o que são uma tarefa, uma rota e uma execução, leia
as primeiras seções do [manual](MANUAL.pt.md). Aqui você precisa de:

- o orch instalado;
- uma pasta que seja um repositório git com pelo menos um commit;
- `claude` ou `codex` instalado e com a sessão iniciada. As receitas *Econômica*
  e *Própria* são recusadas sem um dos dois: as tarefas grandes precisam ter para
  onde ir.

## As três receitas

Uma receita escreve uma única vez alguns ajustes comuns. Não fica registrado qual
você escolheu, então cada coisa é alterada onde está. Os detalhes estão em
[CONFIG.md, *Recipes*](CONFIG.md#recipes-f31) (em inglês).

| Receita | Quem faz as tarefas pequenas | Quem revisa | Quanto custa | Para onde vai o seu código |
|---|---|---|---|---|
| **Simples** (`simple`) | Claude ou Codex, como as grandes | outro programa de IA instalado; com um só, ninguém | o seu plano do Claude ou do Codex | para a empresa de cada programa que você usa |
| **Econômica** (`economic`) | um modelo do OpenRouter, pelo [opencode](https://opencode.ai/docs/providers) | [Open Code Review](https://github.com/alibaba/open-code-review) (`ocr`) | o seu plano nas tarefas grandes, e o OpenRouter por token nas pequenas e nas revisões | também para o OpenRouter e a empresa que serve o modelo |
| **Própria** (`own`) | um modelo no seu próprio servidor, pelo [pi](https://github.com/earendil-works/pi) | Open Code Review | o seu plano nas tarefas grandes, as horas do seu servidor, e o revisor se for pago | também para o seu servidor, e para o provedor do revisor |

Tanto o programa que faz uma tarefa como o Open Code Review enviam o seu código
ao provedor do modelo deles. O que é enviado ao `ocr` está descrito em
[CONFIG.md, *Open Code Review*](CONFIG.md#open-code-review-reviewer-ocr).

## Simples

Na pasta do seu projeto:

```sh
orch init
orch doctor
orch run
```
O `orch init` faz algumas perguntas; a receita que ele propõe é `simple`. Uma
tarefa nunca é revisada pelo programa que a escreveu, então para haver revisão é
preciso um segundo entre `claude`, `codex`, `gemini` ou `opencode`.

## Econômica

### 1. Uma chave do OpenRouter com limite de crédito

Crie uma chave em [openrouter.ai](https://openrouter.ai) e **coloque um limite de
crédito nela**. O OpenRouter permite que uma chave tenha um limite que se renova
por dia, semana ou mês ([a página de limites deles](https://openrouter.ai/docs/api/reference/limits)).
O orch não consegue verificar se a sua chave tem um, e não conta o que o revisor
gasta.

### 2. Dê a chave ao opencode

A [documentação do opencode](https://opencode.ai/docs/providers) diz para
conectar uma conta do OpenRouter ou definir `OPENROUTER_API_KEY`. Para
conectá-la:

```sh
opencode auth login
```
Verifique:

```sh
opencode models
orch recipe models
```
Está certo quando os dois listam modelos que começam com `openrouter/`:

```
opencode  openrouter/deepseek/deepseek-v3.2
opencode  openrouter/qwen/qwen3-coder
```
Um aplicativo aberto pelo Finder não vê uma chave que só está exportada no
arquivo de inicialização do seu terminal. Uma chave salva com
`opencode auth login` não tem esse problema.

### 3. Prepare o projeto

Um projeto novo:

```sh
orch init --recipe economic --exec openrouter/qwen/qwen3-coder --review deepseek/deepseek-v3.2
```
Um projeto que já usa o orch:

```sh
orch recipe add economic --exec openrouter/qwen/qwen3-coder --review deepseek/deepseek-v3.2
```
Cada ajuste é impresso como `set` (gravado) ou `left` (deixado como estava):

```
Recipe economic:
  set   model_router.yaml claude/sonnet — plans and closes
  set   model_router.yaml opencode/qwen3-coder — does the small tasks
  set   verify.review_model
  set   budgets.yaml conservative.opencode — 20000000 tokens a day
```
Num projeto que já existe, só são substituídos os ajustes que continuam como o
orch os escreveu, e algumas linhas dizem o que mudar à mão. Num projeto novo as
tarefas pequenas vão para uma branch local, `orch/work` (veja *Onde fica o
trabalho*).

O orçamento de 20 milhões de tokens por dia é um teto para o orch, não para o seu
dinheiro: o orch para de começar tarefas novas ao chegar a uma parte dele (70% na
configuração que você recebe). O que protege o dinheiro é o limite da chave.

### 4. Prepare o revisor

Instale o `ocr` 1.15.1 ou mais novo
([como instalar](https://github.com/alibaba/open-code-review)), por exemplo:

```sh
brew install open-code-review
```
O orch usa uma configuração do `ocr` só dele, não a que você talvez já tenha. Dê
a ela a sua chave e teste:

```sh
mkdir -p -m 700 "$HOME/.orch/ocr"
OCR_HOME="$HOME/.orch/ocr" ocr config provider
OCR_HOME="$HOME/.orch/ocr" ocr llm test
```
`ocr llm test` envia uma conversa curta ao modelo dessa configuração, então pode
custar dinheiro. Se imprimir um erro, resolva antes de continuar.

Depois, na pasta do projeto, aprove o que vai ser enviado:

```sh
orch approve ocr
```
Ele mostra a pasta, de onde ela foi clonada e esta frase, e espera você digitar
`yes`:

```
Open Code Review will send this project's code to OpenRouter (model deepseek/deepseek-v3.2).
```
**Enquanto você não aprovar, ou quando o `ocr` faltar ou falhar**, outro programa
instalado revisa no lugar dele e gasta a cota dele; a tarefa diz por que o `ocr`
não rodou. O orch não pode aprovar por você.

O `orch run` diz no começo para onde o Open Code Review envia o código, ou que
ainda falta rodar `orch approve ocr`. O `orch doctor` diz o que falta: o
programa, a chave ou a aprovação.

## Própria

### 1. Um servidor com chave

Rode o seu modelo num servidor que fale a API da OpenAI e que **peça uma chave**.
Um servidor acessível pela internet sem chave pode ser usado por qualquer pessoa
que o encontre.

### 2. Configure-o no pi

O pi lê os servidores de `~/.pi/agent/models.json`
([como fazer](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/docs/models.md#configure-a-compatible-endpoint)).
Troque o endereço, o id do modelo e o tamanho do contexto pelos seus:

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
Depois dê a chave ao pi: dentro de `"myserver"`, acrescente o campo `apiKey`. Não
escreva a própria chave ali. Escreva `$MY_SERVER_KEY` para pegá-la de uma
variável de ambiente com esse nome, ou `!` seguido de um comando cuja saída seja
a chave, como `!cat ~/.config/myserver/key`.

Declare também `contextWindow`: o pi supõe 128000 quando você não diz, e um
servidor menor recebe então mais do que cabe nele.

Verifique:

```sh
pi --list-models
orch recipe models
```
Está certo quando o seu modelo aparece com o tamanho do contexto:

```
pi        myserver/qwen3-coder  (context 32K)
```
### 3. Escolha o revisor e prepare o projeto

O revisor não pode ser o modelo que faz a tarefa. Se o seu servidor tem um só
modelo, revise com o OpenRouter (`--ocr-provider openrouter` e um modelo do
OpenRouter em `--review`, com a chave e o limite da receita Econômica). Para
revisar no seu próprio servidor com um segundo modelo:

```sh
orch init --recipe own --exec myserver/qwen3-coder --review qwen3-coder-small --ocr-provider myserver
```
Num projeto que já usa o orch, escreva `orch recipe add own` com as mesmas
opções.

O Open Code Review tem a própria lista de provedores. Acrescente nela o seu
servidor com o mesmo nome que você deu em `--ocr-provider`, e então teste e
aprove:

```sh
mkdir -p -m 700 "$HOME/.orch/ocr"
OCR_HOME="$HOME/.orch/ocr" ocr config provider
OCR_HOME="$HOME/.orch/ocr" ocr llm test
orch approve ocr
```
Sem a aprovação, outro programa instalado revisa, como na *Econômica*.

### 4. Verifique

```sh
orch doctor
```
Ele avisa quando um servidor num endereço público lista os modelos para qualquer
um sem chave, e quando uma tarefa pequena do pi receberia o tamanho de contexto
que o pi supõe. Durante uma execução, o orch pede ao seu servidor os modelos antes
de lhe dar uma tarefa; se ele não responde, as tarefas que precisam dele esperam
e não perdem nenhuma tentativa ([CONFIG.md](CONFIG.md), *`server`*).

## As duas juntas

Prepare o projeto com a *Econômica* e depois acrescente a *Própria*:

```sh
orch recipe add own --exec myserver/qwen3-coder --review qwen3-coder-small --ocr-provider myserver
```
A segunda receita acrescenta a rota pequena e os limites dela. Os ajustes do
revisor ficam como a primeira deixou, e isso é dito:

```
  left  verify.reviewer — verify.reviewer is already ocr: the review's settings stay
  set   concurrency.per_provider.pi
```
## Verifique cada passo antes de uma execução

| Passo | Comando | Está certo quando |
|---|---|---|
| Os programas veem os modelos | `orch recipe models` | o seu modelo está na lista |
| O projeto está em ordem | `orch doctor` | nenhuma verificação está marcada `error`, e o final não diz *Not ready* |
| O revisor responde | `OCR_HOME="$HOME/.orch/ocr" ocr llm test` | não imprime nenhum erro |
| O revisor está aprovado | `orch approve ocr` | você digitou `yes` |

O `orch run` também avisa, antes de começar, de um programa que não está
instalado ou de um modelo que o programa dele não lista, e segue:

```
warning: pi/qwen3-coder: pi does not list myserver/qwen3-coder — no key in this environment, or the model is gone
```
Se o `orch doctor` disser que os agentes claude terão as ferramentas do orch
negadas, rode `orch claude-permissions`, que mostra as regras e pergunta antes de
gravá-las.

## Só as tarefas pequenas, ou por um tempo limitado

```sh
orch run --small
orch run --stop-after 2h
```

`--small` começa só as tarefas cuja rota tem `task_size: small`, as do modelo
aberto. As outras, e o que depende delas, esperam, e a execução as nomeia ao
terminar. `--stop-after` não começa nada novo depois desse tempo; o que já está
rodando termina. Dá para usar os dois juntos.

No aplicativo de desktop, os dois estão na folha *Antes da execução* que se abre
antes de iniciar uma execução, como *Só as tarefas pequenas* e *Não iniciar
tarefas depois de (horas)*, junto com o que a impediria.

## Onde fica o trabalho, e o pull request

Num projeto novo *Econômico* ou *Próprio*, as tarefas terminadas são mescladas na
branch local `orch/work`. Ela não fica ativa na sua pasta, então a pasta não muda
enquanto o orch trabalha. Nada é enviado ao remoto.

Para ver o que ela tem, e depois abrir um único pull request com tudo (no GitHub,
com o `gh`; troque `main` se essa não for a sua branch principal):

```sh
git log --oneline main..orch/work
git push -u origin orch/work
gh pr create --head orch/work --base main
```
## Um hook para parar uma máquina paga

Se o seu servidor é uma máquina que você paga por hora, um hook pode pará-la
quando uma execução termina. Um hook é um comando seu que o orch executa; ele
vive no seu computador e é você quem o aprova
([CONFIG.md, *hooks.yaml*](CONFIG.md#hooksyaml)).

Escreva um script que pare a sua máquina com o comando que o seu provedor
documenta, torne-o executável e informe-o em `~/.orch/hooks.yaml` com o caminho
completo:

```yaml
hooks:
  - events: [run_ended]
    command: ["/full/path/to/stop-machine.sh"]
    timeout_s: 120
```
Depois, num terminal, dentro de um projeto:

```sh
chmod +x /full/path/to/stop-machine.sh
orch approve hooks
```
**Configure também o desligamento por inatividade da própria máquina.** Um hook
só roda quando uma execução chega ao fim: um orch que é morto, ou um computador
que suspende ou fica sem energia, não roda nada, e uma execução que está
esperando o seu servidor não terminou.

## Modelos sugeridos

Lidos em **2026-12-26**. Preços e modelos mudam com frequência. **Nenhum foi
testado com o orch**: são um ponto de partida.

| Trabalho | Modelo | Preço lido, por milhão de tokens (entrada / saída) |
|---|---|---|
| Tarefas pequenas | [`qwen/qwen3-coder`](https://openrouter.ai/qwen/qwen3-coder) | $0.30 / $1.00 |
| Revisão | [`deepseek/deepseek-v3.2`](https://openrouter.ai/deepseek/deepseek-v3.2) | cerca de $0.26 / $0.38 a $0.80 |

Provedores de um mesmo modelo cobram preços diferentes; a página do modelo os
lista.

Para escolher de novo: rode `orch recipe models` para ver o que o seu programa
lista, olhe o preço, o tamanho do contexto e se o modelo chama ferramentas na
página dele em [openrouter.ai/models](https://openrouter.ai/models), e depois de
algumas tarefas compare as rotas com:

```sh
orch metrics
```
No seu próprio servidor, use o melhor modelo de programação que ele aguente com
um contexto do tamanho que você declara.

## Testado / Não testado

| O quê | Situação |
|---|---|
| As três receitas gravam os ajustes | Testado: os testes do orch, e o `orch init` contra programas substitutos |
| Um modelo do OpenRouter fazendo tarefas com a receita *Econômica*, do começo ao fim | Não testado |
| Um modelo real seu através do pi | Não testado |
| Open Code Review com um modelo no seu próprio servidor | Não testado |
| Um modelo servido pelo Google Colab (por exemplo numa L4) | Não testado |

## Google Colab

**Não testado, e uma zona cinzenta.** O
[FAQ do Colab](https://research.google.com/colaboratory/faq.html) coloca
"connecting to remote proxies" (conectar-se a proxies remotos) entre o que não
permite, e restringe mais os ambientes gratuitos. Servir um modelo do Colab para
o seu computador pode muito bem ser entendido assim. Leia o FAQ e decida você;
este guia não dá os passos. O FAQ também diz que ambientes ociosos são
encerrados.

Uma máquina própria, ou uma GPU alugada, são os caminhos que este guia descreve.
