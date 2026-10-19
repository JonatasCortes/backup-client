# 🗄️ Funcionamento do sistema
 
Este documento explica, sem entrar em código, o que o sistema faz e para quê, **do ponto de vista de quem usa o cliente** (`backup-client`): o que você digita, o que acontece e o que fazer quando algo dá errado. O servidor (`backup-server`) aparece só no que você precisa saber dele. Os formatos exatos das mensagens estão em [protocol.md](protocol.md), e a organização do código está em [architecture.md](architecture.md).
 
## Índice
 
* [Para que serve](#para-que-serve)
* [Quem usa](#quem-usa)
* [Como começar: a credencial](#como-começar-a-credencial)
* [Comandos do cliente](#comandos-do-cliente)
* [Exemplo do começo ao fim](#exemplo-do-começo-ao-fim)
* [Como um backup acontece](#como-um-backup-acontece)
* [Como o conteúdo é guardado](#como-o-conteúdo-é-guardado)
* [Retratos](#retratos)
* [Restauração](#restauração)
* [Apagar retratos](#apagar-retratos)
* [Quando algo dá errado](#quando-algo-dá-errado)
* [Isolamento e uso simultâneo](#isolamento-e-uso-simultâneo)
* [O que o anfitrião faz (servidor)](#o-que-o-anfitrião-faz-servidor)
* [Limitações do MVP](#limitações-do-mvp)
---
 
## Para que serve
 
O sistema é um **cofre de backups com histórico**. O servidor roda no computador de um integrante da equipe (o **anfitrião**), e você, que é um dos **membros**, usa o cliente para enviar cópias das suas pastas para ele. Com isso, você consegue:
 
* 🔁 recuperar um arquivo apagado ou modificado, mesmo semanas depois;
* ⏪ voltar uma pasta inteira ao estado em que estava em uma data anterior;
* ☁️ ter uma cópia fora do seu próprio computador, útil se ele quebrar ou for formatado.
> [!TIP]
> **Exemplo:** Ana protege a pasta `Projetos_Faculdade` toda sexta-feira e dá o nome "Entrega parcial" ao backup de hoje. Na terça seguinte ela apaga `trabalho.txt` sem querer. Ela lista seus backups, escolhe o de sexta e o restaura.
 
---
 
## Quem usa
 
| Quem | O que faz | Onde |
|---|---|---|
| 🙋 **Membro (você)** | faz backup, lista, restaura e apaga seus retratos | `backup-client`, no seu próprio computador |
| 🧑‍💻 **Anfitrião** | liga o servidor, cadastra e remove membros | terminal onde o servidor roda |
 
Vários membros usam o mesmo servidor ao mesmo tempo, e cada membro pode proteger **várias pastas** (cada backup informa o nome da pasta a que pertence). O cliente e o servidor rodam em Windows, Linux e macOS.
 
---
 
## Como começar: a credencial
 
Só usa o servidor quem for cadastrado pelo anfitrião. Peça a ele que cadastre o seu nome: ele digita `add-member Ana` no terminal do servidor, e o servidor responde com a **credencial** da Ana, que tem o formato `ID:chave`:
 
```
m_3f9a1c7e5b2d4a60:b3f1c2d4e5f60718293a4b5c6d7e8f90
```
 
O anfitrião envia essa credencial a você por fora (por mensagem, por exemplo). Você a informa **uma vez** ao cliente (`backup-client login`), que a guarda em um arquivo de configuração no seu computador. A partir daí, toda requisição ao servidor leva o ID e a chave.
 
> [!IMPORTANT]
> A chave é mostrada **só uma vez**, no momento do cadastro. O servidor guarda apenas um código derivado dela, que permite conferi-la mas não recuperá-la. Se você perder a credencial, o anfitrião precisa remover o seu cadastro e cadastrá-lo de novo, o que apaga os seus dados.
 
O nome de membro tem de 1 a 32 caracteres, só letras (com acento, se houver), números, `_` e `-`, sem espaços. Dois nomes que diferem só em maiúsculas e minúsculas (`Ana` e `ana`) contam como o mesmo.
 
---
 
## Comandos do cliente
 
O `backup-client` é um programa de linha de comando. Ele guarda a configuração (endereço do servidor e credencial) em um arquivo de configuração do usuário, com permissão restrita ao próprio usuário.
 
| Comando | O que faz |
|---|---|
| `backup-client login --server http://host:8080 --credential <ID:chave>` | Guarda o endereço do servidor e a credencial. É feito uma vez |
| `backup-client backup --path <pasta> [--name <nome>] [--label <texto>]` | Faz o backup da pasta e imprime o ID do retrato criado |
| `backup-client list [--name <nome>]` | Lista os retratos (mais recentes primeiro), com filtro opcional pelo nome da pasta do retrato |
| `backup-client restore --snapshot <snapshot_id> --to <pasta>` | Restaura o retrato dentro da pasta de destino |
| `backup-client delete --snapshot <snapshot_id>` | Apaga o retrato |
 
* Todos os parâmetros têm nome (`--opção valor`, ou `--opção=valor`), podem vir em qualquer ordem, e nenhum comando aceita argumentos soltos. `backup-client <comando> --help` mostra os parâmetros do comando.
* Em caso de erro, o cliente imprime uma mensagem clara e termina com status diferente de zero.
* O cliente nunca mostra a sua chave na tela.
### `login`
 
* Só confere se o endereço (`http://` ou `https://`) e a credencial (`ID:chave`) têm o formato certo e os guarda. **Não** fala com o servidor: um endereço ou uma credencial errados só aparecem no primeiro comando que falar com ele.
* Rodar `login` de novo **substitui** o que estava guardado. É assim que você troca de servidor ou de credencial.
### `backup`
 
* Sem `--name`, o nome da pasta do retrato é o nome da pasta indicada em `--path` (`--path ~/Projetos_Faculdade` vira `Projetos_Faculdade`; `--path .` usa o nome da pasta atual). Use `--name` quando esse nome não for válido, quando duas pastas tiverem o mesmo nome ou quando não houver nome (como na raiz do disco).
* O nome da pasta do retrato (do `--name` ou derivado de `--path`) precisa ter de 1 a 64 caracteres, sem quebra de linha e sem espaço no começo ou no fim. O rótulo (`--label`) é opcional e tem até 100 caracteres, sem quebra de linha.
* Para proteger várias pastas, basta rodar `backup` uma vez para cada uma.
* Entram no retrato só os **arquivos comuns**. O cliente avisa quando pula algo que não faz parte do retrato (links simbólicos e outros arquivos que não são comuns). Pastas vazias e permissões não são guardadas.
* Se um arquivo tiver um nome que o protocolo não aceita (por exemplo, com `\` em Linux, ou com caracteres de controle), o cliente **não envia nada** e diz qual arquivo é o problema.
* Se um arquivo mudar enquanto o backup está sendo feito, o cliente avisa qual foi, **para** e não cria o retrato. Rodar o backup de novo resolve.
* No fim, imprime o ID do retrato criado (`snapshot snap_1 created`).
### `list`
 
* Mostra uma linha por retrato, do mais novo para o mais antigo: o ID, o nome da pasta, a data de criação (**em UTC**, a hora do relógio do servidor), a quantidade de arquivos e, se houver, o rótulo.
* Com `--name`, mostra só os retratos cujo nome de pasta é **exatamente igual** ao informado (maiúsculas e minúsculas contam).
### `restore`
 
* Escolhe o retrato com `--snapshot` e recria os arquivos dele dentro da pasta de destino (`--to`), que é criada se não existir.
* Antes de baixar qualquer arquivo, o cliente confere se **todos** os caminhos do retrato são seguros. Se algum for suspeito (absoluto ou com `..`), ele para sem gravar nada.
* Cada arquivo é conferido (hash e tamanho) antes de ser gravado no lugar final, e a data de modificação original é restaurada. As permissões originais não são guardadas.
* Veja o aviso sobre sobrescrever arquivos na seção [Restauração](#restauração).
### `delete`
 
* Apaga o retrato cujo ID foi informado em `--snapshot`. Só o **registro** é apagado: os arquivos continuam guardados no servidor (veja [Limitações](#limitações-do-mvp)).
---
 
## Exemplo do começo ao fim
 
```
# Terminal do anfitrião (servidor rodando)
> add-member Ana
Member "Ana" registered.
Credential (shown only once): m_3f9a1c7e5b2d4a60:b3f1c2d4e5f60718293a4b5c6d7e8f90
Send it to the member.
 
# Computador da Ana
$ backup-client login --server http://192.168.0.10:8080 --credential m_3f9a1c7e5b2d4a60:b3f1c2d4e5f60718293a4b5c6d7e8f90
$ backup-client backup --path ~/Projetos_Faculdade --label "Entrega parcial"
snapshot snap_1 created
$ backup-client backup --path ~/Fotos
snapshot snap_2 created
$ backup-client list
snap_2  Fotos               2026-10-15 11:40  120 files
snap_1  Projetos_Faculdade  2026-10-15 11:35  3 files   Entrega parcial
$ backup-client restore --snapshot snap_1 --to ~/restaurado
```
 
---
 
## Como um backup acontece
 
```mermaid
flowchart TD
    START(["💻 Iniciar backup"])
 
    subgraph P1["① PROPOSTA DO BACKUP"]
        direction TB
        A["💻 Percorrer a pasta e calcular<br/>o hash de cada arquivo"]
        B["📤 Enviar hashes ao servidor<br/>POST /v1/backup/propose"]
        C["🗄️ Identificar os blobs ausentes"]
        D["📥 Retornar lista dos hashes ausentes"]
 
        A --> B --> C --> D
    end
 
    subgraph P2["② ENVIO DOS BLOBS AUSENTES"]
        direction TB
        E{"Existem blobs<br/>pendentes de envio?"}
        E_SIM(["SIM"])
        E_NAO(["NÃO"])
 
        F["💻 Enviar próximo blob<br/>PUT /v1/blobs/{hash}"]
        G["🗄️ Recalcular o hash<br/>e conferir a integridade"]
        H(["✅ 201 Created<br/>Blob armazenado"])
 
        E --> E_SIM
        E --> E_NAO
        E_SIM --> F
        F --> G --> H
        H --> E
    end
 
    subgraph P3["③ CRIAÇÃO DO RETRATO"]
        direction TB
        I["💻 Enviar lista de arquivos<br/>POST /v1/snapshots"]
        J["🗄️ Verificar se todos<br/>os blobs existem"]
        K(["✅ 201 Created<br/>Retornar ID do retrato"])
 
        I --> J --> K
    end
 
    START --> A
    D --> E
    E_NAO --> I
 
    classDef client fill:#BFDBFE,stroke:#1D4ED8,color:#000,stroke-width:2px
    classDef server fill:#E9D5FF,stroke:#7E22CE,color:#000,stroke-width:2px
    classDef decision fill:#FDE68A,stroke:#B45309,color:#000,stroke-width:2px
    classDef yes fill:#BBF7D0,stroke:#15803D,color:#000,stroke-width:2px
    classDef no fill:#FECACA,stroke:#DC2626,color:#000,stroke-width:2px
    classDef success fill:#BBF7D0,stroke:#15803D,color:#000,stroke-width:2px
    classDef start fill:#DBEAFE,stroke:#2563EB,color:#000,stroke-width:2px
 
    class START start
    class A,B,F,I client
    class C,D,G,J server
    class E decision
    class E_SIM yes
    class E_NAO no
    class H,K success
 
    style P1 fill:#EFF6FF,stroke:#60A5FA,stroke-width:2px,color:#000
    style P2 fill:#F5F3FF,stroke:#A78BFA,stroke-width:2px,color:#000
    style P3 fill:#F0FDF4,stroke:#4ADE80,stroke-width:2px,color:#000
 
    linkStyle default stroke:#64748B,stroke-width:2px
```
 
1. O cliente percorre a pasta, calcula o hash de cada arquivo e pergunta ao servidor: "destes hashes, quais você não tem?".
2. O cliente envia só os blobs que faltam, um de cada vez. Para cada um, o servidor calcula o hash de novo e recusa se não bater com o informado, o que protege contra dados corrompidos no caminho.
3. O cliente envia a lista de arquivos da pasta. O servidor confere se todos os blobs existem e cria o retrato.
Se a conexão cair no meio, **nenhum retrato novo aparece** e os anteriores continuam intactos. Os arquivos que já tinham sido enviados ficam no servidor, então rodar o backup de novo **não** os reenvia.
---
 
## Como o conteúdo é guardado
 
Cada arquivo é guardado como um **blob**: o conteúdo completo do arquivo, identificado pelo seu **hash** (SHA-256, uma sequência de 64 caracteres que só é igual quando o conteúdo é idêntico).
 
Isso evita guardar o mesmo conteúdo duas vezes (**deduplicação**):
 
* Se um arquivo não mudou desde o último backup, o cliente não o envia de novo.
* Renomear ou copiar um arquivo não ocupa espaço novo.
* Dois arquivos com o mesmo conteúdo, em pastas diferentes, viram um só blob.
> [!IMPORTANT]
> A deduplicação vale **dentro dos seus dados**. Membros diferentes não compartilham blobs, então ninguém consegue descobrir o que os outros guardam.
 
---
 
## Retratos
 
Cada backup gera um **retrato** (*snapshot*): o registro de como a pasta estava naquele instante, com a lista de todos os arquivos (caminho, tamanho, data de modificação e hash). Um retrato nunca é alterado depois de criado. Ele tem:
 
| Campo | O que é |
|---|---|
| 🆔 **ID** | identificador do retrato, como `snap_3` |
| 🕒 **Data de criação** | pelo relógio do servidor |
| 📁 **Nome da pasta** | ex.: `Projetos_Faculdade`; permite listar só os retratos de uma pasta |
| 🏷️ **Rótulo** (opcional) | ex.: "Antes de formatar o PC", para reconhecer cada versão |
 
O servidor só cria um retrato se **todos os blobs dele já estiverem guardados**. Assim, todo retrato que aparece na lista pode ser restaurado por inteiro.
 
---
 
## Restauração
 
Você lista os retratos, escolhe um, e o cliente pede a lista de arquivos e baixa o conteúdo de cada um para uma pasta de destino. Antes de gravar cada arquivo, o cliente confere o hash e o tamanho do que baixou. Quem escreve os arquivos no seu computador é o cliente: o servidor só entrega os dados.
 
> [!WARNING]
> A restauração **sobrescreve** os arquivos de mesmo nome que já existirem na pasta de destino e não apaga os que existem hoje e não estavam no retrato. Para poder voltar ao estado atual depois de restaurar uma versão antiga, faça um backup antes, ou restaure em uma pasta nova.
 
---
 
## Apagar retratos
 
Não existe exclusão automática: só você decide, manualmente, quando apagar um retrato. No MVP, apagar remove **só o registro** do retrato. Os blobs continuam guardados no disco do servidor (veja [Limitações](#limitações-do-mvp)).
 
---
 
## Quando algo dá errado
 
O cliente sempre termina com status diferente de zero e uma mensagem. As mais comuns:
 
| Mensagem | O que significa | O que fazer |
|---|---|---|
| `not logged in: run backup-client login first` | Ainda não há endereço nem credencial guardados | Rode `login` |
| `cannot reach the server at <endereço>: ...` | O servidor está desligado, o endereço está errado ou a rede falhou | Confira o endereço e se o servidor está rodando |
| `the server did not accept your credential: run backup-client login again` | O ID ou a chave não conferem (ou o seu cadastro foi removido) | Rode `login` com a credencial certa, ou peça uma nova ao anfitrião |
| `the file <caminho> changed while it was being backed up: run the backup again` | O arquivo foi modificado durante o backup | Rode o backup de novo |
| `the server refused the snapshot: check --name, --label and the file names` | O nome da pasta, o rótulo ou algum nome de arquivo não foi aceito | Use `--name` e `--label` válidos |
| `the server is missing files that were just uploaded: run the backup again` | O servidor perdeu algo que acabou de receber | Rode o backup de novo |
| `snapshot <id> not found` | O retrato não existe (ou é de outro membro) | Confira o ID com `list` |
| `the server failed: look at the server terminal` | Erro inesperado no servidor | Avise o anfitrião |
| `missing required option --path` | Faltou um parâmetro obrigatório (o nome da opção aparece na mensagem) | Rode o comando com `--help` e informe a opção |
| `unexpected argument "<arg>": run backup-client <command> --help` | Foi escrito algo sem o nome do parâmetro (por exemplo, `backup minha-pasta`) | Escreva o parâmetro com nome (`backup --path minha-pasta`) |
| `cannot derive a folder name from <path>: use --name` | A pasta indicada em `--path` não tem nome (como a raiz do disco) | Use `--name` |
| `invalid snapshot id <id>: use an ID shown by backup-client list` | O ID digitado não tem o formato `snap_` seguido de um número | Copie o ID mostrado pelo `list` |
| `invalid response from the server: file <caminho> has no Content-Length` | O servidor respondeu fora do combinado (ou há um proxy no caminho) | Avise o anfitrião |
| `interrupted` | Você apertou `Ctrl+C` | Rode o comando de novo |
 
---
 
## Isolamento e uso simultâneo
 
* 🙈 Você só enxerga os seus próprios dados. Pedir um retrato ou arquivo de outro membro tem a mesma resposta de pedir algo que não existe ("não encontrado"), para não revelar o que há no servidor.
* 👥 Vários membros podem usar o servidor ao mesmo tempo, inclusive fazendo backups em paralelo, sem que um interfira no outro.
* 💻 Você pode usar a mesma credencial em mais de um computador (rode `login` em cada um).
---
 
## O que o anfitrião faz (servidor)
 
O anfitrião digita estes comandos no terminal onde o servidor está rodando. Não existe nenhuma forma de cadastrar ou remover membros pela rede, então ninguém de fora consegue fazer isso.
 
| Comando | O que faz |
|---|---|
| ➕ `add-member <nome>` | Cadastra o membro e imprime a credencial (`ID:chave`), que aparece só desta vez |
| 📋 `list-members` | Mostra, para cada membro, o nome, o ID e a data de cadastro |
| ➖ `remove-member <nome> --yes` | Remove o membro e apaga **todos** os dados dele. Sem `--yes`, nada é apagado |
| ❔ `help` | Lista os comandos |
 
* Se o terminal do servidor fechar, o servidor **continua** atendendo os clientes (só não há como digitar comandos).
* Ao apertar <kbd>Ctrl</kbd>+<kbd>C</kbd>, o servidor deixa terminar as requisições em andamento (por até 10 segundos) e encerra.
* Remover um membro enquanto ele faz um backup faz o backup dele falhar. É aceitável: o anfitrião sabe o que está fazendo.
---
 
## Limitações do MVP
 
O MVP é a versão mais simples que permite vários clientes protegerem várias pastas cada um. Estas coisas ficam **de fora**, de propósito:
 
| O que falta | Consequência |
|---|---|
| **TLS (HTTPS)** | O servidor fala HTTP puro: a chave trafega sem criptografia. Use em rede confiável, por VPN ou por um túnel que ofereça HTTPS |
| **Agendamento** | O backup só acontece quando você manda o cliente fazê-lo |
| **Retomada e envio paralelo** | O cliente envia um blob por vez, e um backup interrompido recomeça do zero (mas os blobs já enviados não são reenviados) |
| **Pastas vazias, permissões e links simbólicos** | Não fazem parte do retrato |
| **Retrato duplicado** | Repetir um backup cuja resposta se perdeu pode criar dois retratos iguais |
| **Coleta de lixo** | Apagar um retrato não libera espaço: os blobs ficam no disco. Para liberar, é preciso apagar a pasta de dados do membro (remover e recadastrar) |
| **Cota de espaço** | O servidor não limita quanto cada membro guarda. O anfitrião confia nos membros e acompanha o disco |
| **Convite de uso único** | A credencial é entregue direto pelo anfitrião. Se for perdida, o membro precisa ser recadastrado |
| **Criptografia dos dados no disco** | Quem tiver acesso ao disco do servidor consegue ler os blobs |
 
Estes itens podem entrar depois do MVP, e o mais provável é começar pelo comando de coleta de lixo e pela cota.
