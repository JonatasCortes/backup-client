# 🏗️ Arquitetura
 
Este documento mostra com o que o `backup-client` é feito e onde fica cada coisa no código. Para saber o que o sistema faz, veja [functioning.md](functioning.md). Para o formato das mensagens trocadas com o servidor, veja [protocol.md](protocol.md). Para as regras de código, veja [CONTRIBUTING.md](../CONTRIBUTING.md).
 
## Índice
 
* [Tecnologias](#tecnologias)
* [Estrutura de pastas do cliente](#estrutura-de-pastas-do-cliente)
* [Quem pode importar quem](#quem-pode-importar-quem)
* [Quem valida o quê](#quem-valida-o-quê)
* [Configuração em disco](#configuração-em-disco)
* [Parâmetros dos comandos](#parâmetros-dos-comandos)
* [Como cada comando funciona por dentro](#como-cada-comando-funciona-por-dentro)
* [Escrita segura ao restaurar](#escrita-segura-ao-restaurar)
* [Mensagens e códigos de saída](#mensagens-e-códigos-de-saída)
* [O servidor](#o-servidor)
* [Verificação manual com o servidor real](#verificação-manual-com-o-servidor-real)
---
 
## Tecnologias
 
O cliente é escrito em **Go 1.22 ou mais novo**, sem CGO, para compilar em Windows, Linux e macOS com um único `go build`.
 
> [!TIP]
> **Por que a mesma versão do servidor?** O cliente não usa o roteador de HTTP do Go 1.22, mas manter a mesma versão nos dois repositórios deixa a equipe com uma instalação só do Go.
 
Usamos **somente a biblioteca padrão**:
 
| Pacote | Para quê |
|---|---|
| 🌐 `net/http` | falar com o servidor |
| 🧾 `encoding/json` | ler e escrever JSON (corpo das requisições e arquivo de configuração) |
| 🔐 `crypto/sha256` | calcular o hash de cada arquivo e conferir o que foi baixado |
| 💾 `os`, `io`, `io/fs`, `path/filepath` | arquivos e pastas do usuário |
| 🔄 `context` | cancelamento (`Ctrl+C` no meio de um backup) |
| 🚩 `flag` | parâmetros e subcomandos |
| 🧪 `testing`, `net/http/httptest` | testes, com um servidor de mentira em porta local |
 
> [!NOTE]
> Não usar frameworks de linha de comando nem bibliotecas externas. Uma dependência externa só entra com justificativa escrita no Pull Request (o que ela resolve e por que a biblioteca padrão não basta).
 
**Verificação automática:** um workflow do GitHub Actions (`.github/workflows/ci.yml`) roda `gofmt`, `go vet`, `go build` e `go test ./...` em Linux, Windows e macOS a cada Pull Request. Isso garante que o código funciona nos três sistemas sem depender da máquina de cada pessoa. No Linux e no macOS, o teste roda também com `-race`, o detector de acessos simultâneos à mesma variável.
 
> [!NOTE]
> O programa **não usa CGO**: o `go build` roda com `CGO_ENABLED=0`. Só o passo de teste liga o CGO (`CGO_ENABLED=1`), porque o `-race` do Go exige. O Windows fica de fora do `-race` por depender de um compilador C; como o código é o mesmo nos três sistemas, rodar nos outros dois basta.
 
---
 
## Estrutura de pastas do cliente
 
```
backup-client/
├── README.md
├── CONTRIBUTING.md
├── docs/
│   ├── architecture.md
│   ├── functioning.md
│   └── protocol.md
├── .github/workflows/ci.yml
│
├── go.mod
├── main.go                ← run e dispatch: escolhe o subcomando, trata erros e Ctrl+C e devolve o código de saída
├── wiring.go              ← defaultHandlers: a tabela "comando → função"
├── main_test.go
│
├── config/                ← arquivo de configuração e formato da credencial
│   ├── config.go
│   └── *_test.go
│
├── scan/                  ← percorre a pasta e calcula os hashes
│   ├── scan.go
│   └── *_test.go
│
├── httpclient/            ← fala com as rotas do protocolo
│   ├── client.go          ← as sete rotas
│   ├── types.go           ← tipos do protocolo (arquivo, retrato, resumo)
│   ├── errors.go          ← erros do servidor como tipos Go
│   └── *_test.go
│
└── commands/              ← a lógica de cada subcomando
    ├── login.go
    ├── backup.go
    ├── list.go
    ├── delete.go
    ├── restore.go
    └── *_test.go
```
 
> [!NOTE]
> Cada arquivo de teste (`_test.go`) fica na mesma pasta do arquivo que ele testa. Veja a seção **Testes** do [CONTRIBUTING.md](../CONTRIBUTING.md).
 
| Pacote | Responsabilidade |
|---|---|
| `config` | Ler, gravar e conferir o arquivo de configuração (endereço do servidor e credencial) e o formato da credencial |
| `scan` | Percorrer uma pasta, listar só os arquivos comuns, avisar do que foi pulado e calcular o SHA-256 de cada arquivo em fluxo |
| `httpclient` | Falar com as sete rotas do protocolo: montar as requisições, enviar o cabeçalho `Authorization`, ler as respostas e transformar os erros do servidor em erros Go |
| `commands` | A lógica de cada subcomando (`login`, `backup`, `list`, `restore`, `delete`): junta os outros pacotes e escreve o resultado na tela |
| `main` | Escolher o subcomando (`main.go`), manter a tabela de comandos (`wiring.go`), cancelar tudo no `Ctrl+C` e devolver o código de saída |
 
---
 
## Quem pode importar quem
 
Esta regra evita dependências circulares e permite que várias pessoas trabalhem em paralelo. Cada seta significa "importa":
 
```mermaid
flowchart TD
    main["main.go"] --> commands["commands/"]
    main --> config["config/"]
    main --> httpclient["httpclient/"]
    commands --> scan["scan/"]
    commands --> httpclient
    commands --> config
 
    classDef entry fill:#fde68a,stroke:#b45309,color:#000
    classDef layer fill:#bfdbfe,stroke:#1d4ed8,color:#000
    classDef leaf fill:#bbf7d0,stroke:#15803d,color:#000
    class main entry
    class commands layer
    class config,scan,httpclient leaf
```
 
* `config`, `scan` e `httpclient` **não importam nenhum outro pacote do projeto**, nem um ao outro.
* `commands` importa os três, mas **nunca** o `main`.
* `main.go` importa todos e é quem os conecta.
> [!TIP]
> Para o `commands` ser testado sem rede e sem a pasta de configuração, ele declara no próprio arquivo uma **interface** com só os métodos que usa do `httpclient` e do `config`. O `main.go` entrega o objeto real, e os testes entregam uma versão falsa.
 
O `main.go` tem a função `run(ctx, args, stdout, stderr) int`: ela recebe os parâmetros (sem o nome do programa) e as duas saídas e devolve o código de saída. O `main` só cria o contexto que é cancelado no `Ctrl+C`, chama a `run` e encerra o programa com esse código. A `run` chama a `dispatch`, que escolhe o subcomando pela primeira palavra, numa tabela (`defaultHandlers`, em `wiring.go`), entrega a ele os parâmetros restantes e converte o resultado em mensagem e código de saída. Cada função de comando tem a forma `func(ctx context.Context, args []string, stdout, stderr io.Writer) error` e lê os próprios parâmetros com um `flag.FlagSet` (veja [Parâmetros dos comandos](#parâmetros-dos-comandos)). Assim, os testes executam o programa inteiro sem precisar de um terminal de verdade, e cada nova função de comando muda só a sua linha da tabela.
 
---
 
## Quem valida o quê
 
O **servidor é a autoridade** sobre o formato dos dados: ele aplica todas as regras do [protocol.md](protocol.md) e recusa o que estiver errado. Como o cliente é outro repositório e não pode importar o código do servidor, ele repete só o que precisa para **agir com segurança** ou para **falhar cedo, com uma mensagem útil**:
 
| O que o cliente confere | Quando | Por quê |
|---|---|---|
| Todos os parâmetros obrigatórios foram informados e não sobrou argumento solto | no começo de cada comando, antes de qualquer outra coisa | Falhar sem ter feito nada, com uma mensagem que cita a opção |
| Forma da credencial (`ID:chave`) e do endereço do servidor (começa com `http://` ou `https://` e tem endereço) | no `login` | Um erro de digitação aparece na hora, e não só no primeiro backup |
| A pasta do backup existe e é uma pasta | no `backup`, antes de qualquer envio | Falhar sem ter feito nada |
| Cada caminho de arquivo é aceito pelo protocolo (sem `\`, sem caracteres de controle, até 4096 caracteres) | no `backup`, **antes** de enviar qualquer arquivo | O servidor só diria `INVALID_REQUEST`, sem dizer qual arquivo é o problema. O cliente sabe, e mostra |
| Cada caminho do retrato é seguro (relativo, sem `..`) | no `restore`, **antes** de baixar qualquer coisa | Nunca gravar fora da pasta de destino, mesmo que o servidor tenha aceitado o caminho |
| O hash e o tamanho do que foi baixado | no `restore`, antes de gravar o arquivo final | Nunca gravar um arquivo corrompido |
 
O cliente **não** repete as regras do nome da pasta (`--name`) nem do rótulo (`--label`): se o servidor recusar o retrato com `INVALID_REQUEST`, a mensagem pede para conferir esses dois valores e os nomes dos arquivos. Isso custa pouco, porque os arquivos já enviados ficam guardados no servidor e **não** são reenviados na próxima tentativa (veja o [protocol.md](protocol.md)).
 
> [!NOTE]
> Se uma regra do [protocol.md](protocol.md) mudar, as conferências do cliente que a repetem (as duas de caminho) precisam mudar junto, no mesmo Pull Request.
 
---
 
## Configuração em disco
 
A configuração é um arquivo `config.json` dentro da pasta `backup-client` do diretório de configuração do usuário (`os.UserConfigDir()`):
 
| Sistema | Caminho |
|---|---|
| Linux | `~/.config/backup-client/config.json` |
| macOS | `~/Library/Application Support/backup-client/config.json` |
| Windows | `%AppData%\backup-client\config.json` |
 
```json
{
  "server": "http://192.168.0.10:8080",
  "credential": "m_3f9a1c7e5b2d4a60:b3f1c2d4e5f60718293a4b5c6d7e8f90"
}
```
 
| Regra | Por quê |
|---|---|
| O endereço do servidor é guardado **sem a barra final** (`http://host:8080`, e não `http://host:8080/`) | As rotas começam com `/v1`, e uma barra a mais quebraria o endereço |
| A pasta é criada com permissão `0700` e o arquivo com `0600` | Só o próprio usuário lê a credencial (o Windows ignora esses valores) |
| O arquivo é gravado em um arquivo temporário e depois renomeado | Se o computador desligar no meio, o arquivo nunca fica pela metade |
| O `login` **não fala com o servidor**: só confere a forma dos dados e grava | Um endereço ou uma credencial errados aparecem no primeiro comando que falar com o servidor |
| Rodar o `login` de novo substitui o arquivo inteiro | É assim que se troca de servidor ou de credencial |
| Os outros comandos, sem o arquivo, param com `not logged in: run backup-client login first` | A mensagem diz o que fazer |
| O pacote `config` recebe o caminho da pasta como parâmetro | Os testes usam uma pasta temporária e nunca tocam a configuração real |
 
---
 
## Parâmetros dos comandos
 
| Comando | Parâmetros obrigatórios | Parâmetros opcionais |
|---|---|---|
| `login` | `--server`, `--credential` | nenhum |
| `backup` | `--path` | `--name`, `--label` |
| `list` | nenhum | `--name` |
| `restore` | `--snapshot`, `--to` | nenhum |
| `delete` | `--snapshot` | nenhum |
 
| Regra | Por quê |
|---|---|
| Todo valor é um parâmetro **com nome** (`--path ~/Fotos`, ou `--path=~/Fotos`). Nenhum comando aceita argumento solto | O pacote `flag` do Go para de ler opções no primeiro argumento sem `-`. Com parâmetros nomeados, a ordem nunca importa, e nenhum comando precisa de leitura própria de argumentos |
| Cada comando cria o próprio `flag.FlagSet` com `flag.ContinueOnError` e a saída de erros do programa como destino das mensagens | O erro volta como `error` e quem decide o código de saída é o `main`. Com `flag.ExitOnError`, o comando encerraria o programa por conta própria e os testes não conseguiriam conferir nada |
| Se sobrar argumento solto, o comando devolve `unexpected argument "<arg>": run backup-client <command> --help` | Falhar cedo e dizer o que fazer |
| Se faltar um parâmetro obrigatório (ou ele vier vazio), o comando devolve `missing required option --path` (com o nome da opção que faltou) | Idem |
| Um parâmetro desconhecido produz a mensagem do próprio `flag` (`flag provided but not defined`), seguida da ajuda do comando | Não vale reescrever o que a biblioteca padrão já faz |
| `<comando> --help` mostra a ajuda do comando e termina com código `0` (o `flag` devolve `flag.ErrHelp`, e o `dispatch` o trata como sucesso) | Pedir ajuda não é uma falha |
| `--name` significa sempre **o nome da pasta do retrato** (`folder_name` no protocolo): no `backup` define o nome, no `list` filtra | Uma ideia, um nome |
| Sem `--name`, o `backup` converte `--path` em caminho absoluto (`filepath.Abs`) e usa o último elemento dele (`filepath.Base`). Assim, `--path .` e `--path ~/Fotos/` funcionam. Se não sobrar nome (por exemplo, a raiz do disco), o comando devolve `cannot derive a folder name from <path>: use --name` | O nome padrão é previsível e nunca vazio |
 
---
 
## Como cada comando funciona por dentro
 
| Comando | O que acontece |
|---|---|
| `login` | O `commands` confere a forma do endereço e da credencial e o `config` grava o arquivo |
| `backup` | **1.** o `scan` percorre a pasta indicada em `--path` e calcula o hash de cada arquivo; **2.** `POST /v1/backup/propose` com todos os hashes; **3.** `PUT /v1/blobs/{hash}` para cada hash que falta, **um por vez**; **4.** `POST /v1/snapshots` com a lista de arquivos; **5.** imprime o ID do retrato |
| `list` | `GET /v1/snapshots` (com `?folder=` se o `--name` foi informado) e imprime uma linha por retrato |
| `delete` | `DELETE /v1/snapshots/{id}`, com o ID de `--snapshot`, e imprime a confirmação |
| `restore` | **1.** `GET /v1/snapshots/{id}`, com o ID de `--snapshot`; **2.** confere se todos os caminhos são seguros; **3.** para cada arquivo, `GET /v1/blobs/{hash}` e a escrita segura da próxima seção |
 
Detalhes do `backup`:
 
* O nome da pasta do retrato é o `--name` ou, sem ele, o nome derivado de `--path` (veja [Parâmetros dos comandos](#parâmetros-dos-comandos)).
* O `size` de cada arquivo é o número de bytes **lidos ao calcular o hash**, e não o tamanho que o sistema operacional informou, para os dois números nunca discordarem. O `mod_time` vem do sistema operacional e é enviado em UTC.
* Os caminhos são guardados com `/` como separador (`filepath.ToSlash`), relativos à pasta protegida.
* O hash é calculado lendo o arquivo em fluxo, e o arquivo é lido **de novo** no envio, sem nunca ser carregado inteiro na memória.
* Se um arquivo mudar entre o cálculo do hash e o envio, o servidor responde `INVALID_HASH`: o cliente avisa qual arquivo mudou, **para** e **não** cria o retrato. Rodar o backup de novo resolve.
* Só entram arquivos comuns. Links simbólicos e outros tipos de arquivo ficam de fora, e o cliente avisa quais foram pulados na saída de erros. Pastas vazias não entram.
* Se uma etapa falhar, nenhum retrato é criado, e os arquivos já enviados continuam no servidor.
Detalhes do `list`: cada linha mostra o ID, o nome da pasta, a data de criação **em UTC** (`2026-10-15 11:35`), a quantidade de arquivos e, se houver, o rótulo, como no exemplo do [functioning.md](functioning.md).
O ID do retrato (`--snapshot`) e o valor de `--name` são colocados na URL **codificados para URL** (por exemplo, com `url.PathEscape` e `url.Values`), pois o nome da pasta pode ter espaços e acentos. O cliente **não** confere o formato do ID: quem decide se ele está malformado é o servidor.
 
---
 
## Escrita segura ao restaurar
 
O cliente escreve arquivos no computador de quem o usa, então esta é a parte em que um erro causa mais dano. O servidor só entrega os dados: quem decide **onde** e **como** gravar é o cliente.
 
| Regra | Como |
|---|---|
| **Nada é baixado antes de conferir todos os caminhos** | Se **algum** caminho do retrato for absoluto ou tiver `..`, o restore para com erro, sem baixar nem gravar nenhum arquivo |
| **Nunca fora do destino** | O caminho do retrato (com `/`) é convertido para o separador do sistema (`filepath.FromSlash`), juntado à pasta de destino, e o resultado precisa continuar **dentro** dela (confira com `filepath.Rel`: o resultado não pode começar com `..`) |
| **Pastas que faltam são criadas** | `os.MkdirAll` com permissão `0755`. Isso vale também para a própria pasta de destino |
| **Arquivo temporário na mesma pasta do destino final** | `os.CreateTemp` na pasta do arquivo final (renomear só é um passo único dentro do mesmo disco) |
| **Conferir antes de trocar** | Enquanto grava, o cliente calcula o SHA-256 (`io.MultiWriter`) e conta os bytes. No fim, o hash precisa ser o do retrato e o tamanho precisa ser o `Content-Length` da resposta |
| **Se não conferir** | O temporário é apagado, o arquivo final **não é tocado** e o restore para com um erro que cita o arquivo |
| **Trocar** | `os.Rename` do temporário para o arquivo final, que **substitui** o que já existia |
| **Data de modificação** | `os.Chtimes` com o `mod_time` do retrato |
| **Permissões** | Os arquivos nascem com `0644` e as pastas com `0755`, ajustadas pela `umask` do sistema. As permissões originais não são guardadas (veja o [functioning.md](functioning.md#limitações-do-mvp)) |
| **Nada é apagado** | O cliente só apaga os **próprios** arquivos temporários. Os arquivos que já estavam na pasta de destino e não fazem parte do retrato ficam como estão |
| **Falha no meio** | Os arquivos já restaurados ficam, os temporários são apagados e a mensagem diz qual arquivo falhou. Rodar o restore de novo refaz tudo |
| **Nomes que só diferem em maiúsculas** | Em Windows e macOS, um sobrescreve o outro. O MVP não trata esse caso (veja o [protocol.md](protocol.md)) |
 
> [!WARNING]
> Esta regra de conferir **antes** de trocar existe para o cliente **nunca** destruir um arquivo bom do usuário por causa de um download corrompido ou interrompido. Nenhuma issue pode simplificá-la, por exemplo, gravando direto no arquivo final.
 
---
 
## Mensagens e códigos de saída
 
* Os textos que o programa mostra são em **inglês** (regra do [CONTRIBUTING.md](../CONTRIBUTING.md)).
* O resultado normal vai para a **saída padrão**. Avisos (como arquivos pulados) e erros vão para a **saída de erros**.
* O programa termina com código **0** quando tudo deu certo e **1** quando algo falhou (inclusive um uso errado dos parâmetros). `--help` mostra o texto de uso e termina com `0`.
* Se a pessoa apertar `Ctrl+C`, o `main` cancela o contexto, o comando em andamento para (apagando os temporários que criou), e o programa termina com código `1` e a mensagem `interrupted`.
* **Nenhuma mensagem, em nenhuma situação, mostra a chave nem a credencial.**
O `httpclient` transforma as respostas de erro do servidor em um tipo Go com o código do protocolo, e o `commands` as traduz em mensagens que dizem o que fazer:

| Situação | Mensagem (exemplo) |
|---|---|
| Nenhuma configuração gravada | `not logged in: run backup-client login first` |
| Não conseguiu conectar | `cannot reach the server at http://host:8080: <motivo>` |
| `UNAUTHORIZED` | `the server did not accept your credential: run backup-client login again` |
| `INVALID_HASH` (durante o backup) | `the file <caminho> changed while it was being backed up: run the backup again` |
| `MISSING_BLOBS` | `the server is missing files that were just uploaded: run the backup again` |
| `INVALID_REQUEST` (ao criar o retrato) | `the server refused the snapshot: check --name, --label and the file names` |
| `NOT_FOUND` | `snapshot <id> not found` |
| `INTERNAL_ERROR` | `the server failed: look at the server terminal` |
| `INVALID_REQUEST` (ID malformado, em `restore` ou `delete`) | `invalid snapshot id <id>: use an ID shown by backup-client list` |
| Resposta de um blob sem `Content-Length` | `invalid response from the server: file <caminho> has no Content-Length` |
| Parâmetro obrigatório ausente | `missing required option --path` |
| Argumento solto | `unexpected argument "<arg>": run backup-client <command> --help` |
| Nome da pasta não pôde ser derivado | `cannot derive a folder name from <path>: use --name` |
| Resposta fora do protocolo (corpo que não é JSON) | `unexpected response from the server: HTTP <status>` |
 
---
 
## O servidor
 
O `backup-server` fica em **outro repositório**, por organização, mas faz parte do mesmo projeto.
 
* O cliente **não importa código do servidor**. A única ligação entre os dois é o [protocol.md](protocol.md), que é o contrato, e os exemplos de JSON dele são válidos de verdade e podem ser copiados para os testes do cliente.
* Os testes automáticos de cada pacote usam um servidor de mentira (`httptest.NewServer`). Não existe teste automático que ligue o cliente ao servidor de verdade: a integração entre os dois é conferida manualmente, pelo roteiro da seção [Verificação manual com o servidor real](#verificação-manual-com-o-servidor-real).
* [functioning.md](functioning.md) e [protocol.md](protocol.md) contam o **mesmo comportamento** e o **mesmo contrato** dos arquivos de mesmo nome do repositório do servidor, só que do ponto de vista do cliente. O foco muda, os fatos não: regras, limites, nomes, códigos e exemplos de JSON são os mesmos nos dois repositórios.
---
 
## Verificação manual com o servidor real
 
Como não há teste automático entre cliente e servidor, a integração é conferida à mão com este roteiro. Ele é executado por quem abre ou revisa um Pull Request que mude o que o cliente envia ou recebe (comandos `backup`, `list`, `restore` e `delete`, ou o pacote `httpclient`), e a descrição do Pull Request diz o resultado. **Antes da entrega final do projeto**, o roteiro completo é executado pelo menos uma vez em cada sistema (Windows, Linux e macOS).
 
**Preparação**
 
1. Ligue o servidor com uma pasta de dados vazia e, no terminal dele, rode `add-member Teste`.
2. Rode `backup-client login --server http://<endereço>:8080 --credential <ID:chave>` com a credencial mostrada.
3. Crie uma pasta `origem/` com: um arquivo de texto, um arquivo vazio, uma subpasta com um arquivo, um arquivo com acento e espaço no nome (`relatório final.txt`) e um arquivo grande (algumas centenas de MB).
**Roteiro**
 
| # | O que fazer | O que esperar |
|---|---|---|
| 1 | `backup-client backup --path origem --label primeiro` | Imprime `snapshot snap_1 created` |
| 2 | Repetir o mesmo comando, sem mudar nada | Imprime `snap_2`; a quantidade de arquivos na pasta `blobs/` do membro, no servidor, **não aumenta** |
| 3 | Alterar um arquivo pequeno e repetir o backup | Imprime `snap_3`; aparece **um** blob novo |
| 4 | `backup-client list`, depois `list --name origem` e `list --name outra` | O primeiro e o segundo mostram 3 linhas, mais novo primeiro, com o rótulo `primeiro` em `snap_1`; o terceiro não mostra nenhuma |
| 5 | `backup-client restore --snapshot snap_1 --to restaurado` e comparar com a `origem` original (`diff -r` no Linux e no macOS, `fc` ou outro comparador no Windows) | A pasta é idêntica ao estado de `snap_1`; as datas de modificação foram preservadas |
| 6 | Restaurar de novo na mesma pasta, depois de alterar um arquivo restaurado e de criar um arquivo extra nela | O arquivo alterado volta ao conteúdo do retrato; o arquivo extra **continua lá** |
| 7 | `backup-client delete --snapshot snap_2`, depois `list` e `restore --snapshot snap_2 --to x` | O `list` não mostra mais `snap_2`; o `restore` mostra `snapshot snap_2 not found` |
| 8 | Rodar `login` com uma chave alterada e depois `list` | Mostra `the server did not accept your credential: run backup-client login again` |
| 9 | Desligar o servidor e rodar `list` | Mostra `cannot reach the server at ...` |
| 10 | Durante o backup do arquivo grande, apertar `Ctrl+C` | Mostra `interrupted`, termina com código `1` e **nenhum retrato novo** aparece no `list` |
| 11 | `backup-client backup origem` (sem `--path`) e `backup-client backup --path origem extra` | Mostram `unexpected argument ...` e terminam com código `1`, sem enviar nada |
| 12 | `backup-client backup` (sem nenhum parâmetro) | Mostra `missing required option --path` e termina com código `1` |
