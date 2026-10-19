# 💻 backup-client
 
![Go](https://img.shields.io/badge/Go-1.22%2B-00ADD8?logo=go&logoColor=white)
![CGO](https://img.shields.io/badge/CGO-desativado-red)
![Plataformas](https://img.shields.io/badge/plataformas-Windows_%7C_Linux_%7C_macOS-success)
![Dependências](https://img.shields.io/badge/depend%C3%AAncias_externas-nenhuma-brightgreen)
 
Cliente de linha de comando do sistema de backup com histórico de versões, escrito em Go para a disciplina de Linguagens de Programação. Ele envia as pastas do seu computador para o `backup-server` e permite listar, restaurar e apagar qualquer versão delas.
 
O servidor fica em outro repositório (`backup-server`), e os dois formam o mesmo projeto.
 
## O que ele faz
 
* 📁 Faz backup de **quantas pastas você quiser**, e cada backup vira um **retrato** (uma versão da pasta naquele momento).
* ♻️ Só envia os arquivos que o servidor ainda não tem: se um arquivo não mudou, ele não é enviado de novo.
* 📋 Lista os seus retratos, do mais novo para o mais antigo.
* ⏪ Restaura qualquer retrato em uma pasta que você escolher.
* 🗑️ Apaga os retratos que você não quer mais.
Veja os detalhes em [docs/functioning.md](docs/functioning.md).
## Antes de começar
 
Você precisa de duas coisas:
 
1. **Um servidor rodando.** Normalmente é o computador de um integrante da equipe (o *anfitrião*).
2. **Uma credencial**, que o anfitrião cria para você com o comando `add-member <seu nome>` no terminal do servidor. Ela tem o formato `ID:chave` e aparece **uma única vez**, então guarde-a.
## Como rodar
 
```
go run . <comando>
```
 
Para gerar um executável: `go build -o backup-client .` (no Windows, `backup-client.exe`).
 
## Primeiros passos
 
Informe ao cliente o endereço do servidor e a sua credencial. Isso é feito **uma vez**:
 
```
backup-client login --server http://<endereço-do-servidor>:8080 --credential <ID:chave>
```
 
Depois, é só usar:
 
```
backup-client backup --path ~/MinhaPasta --label "Antes de formatar o PC"
backup-client list
backup-client restore --snapshot snap_1 --to ~/restaurado
backup-client delete --snapshot snap_1
```
 
| Comando | O que faz |
|---|---|
| `login` | Guarda o endereço do servidor e a credencial |
| `backup --path <pasta>` | Envia a pasta e imprime o ID do retrato criado (opções `--name` e `--label`) |
| `list` | Lista os retratos (a opção `--name` filtra pelo nome da pasta do retrato) |
| `restore --snapshot <retrato> --to <pasta>` | Restaura o retrato dentro da pasta de destino |
| `delete --snapshot <retrato>` | Apaga o retrato |
 
Todos os parâmetros têm nome (`--opção valor`) e podem vir em qualquer ordem. `backup-client <comando> --help` mostra os parâmetros de cada comando, e todos eles estão descritos em [docs/functioning.md](docs/functioning.md#comandos-do-cliente).
 
## Onde ficam as suas configurações
 
O endereço do servidor e a credencial ficam em um arquivo `config.json`, dentro da pasta `backup-client` do diretório de configuração do seu usuário:
 
| Sistema | Caminho |
|---|---|
| Linux | `~/.config/backup-client/config.json` |
| macOS | `~/Library/Application Support/backup-client/config.json` |
| Windows | `%AppData%\backup-client\config.json` |
 
Para **trocar de servidor ou de credencial**, rode `login` de novo: ele substitui o arquivo.
 
## Cuidados importantes
 
> [!WARNING]
> **A restauração sobrescreve.** Se a pasta de destino já tiver um arquivo com o mesmo nome de um arquivo do retrato, ele é substituído. Os arquivos que existem hoje e não estavam no retrato **não** são apagados. Para poder voltar ao estado atual depois de restaurar uma versão antiga, faça um backup antes, ou restaure em uma pasta nova.
 
> [!WARNING]
> **A conexão não é criptografada.** O servidor fala HTTP puro, então a sua credencial viaja sem proteção. Use apenas em rede confiável, por uma VPN ou por um túnel que ofereça HTTPS (o cliente aceita endereços `https://`).
 
> [!CAUTION]
> **Proteja a sua credencial.** Ela fica em texto no arquivo de configuração (com permissão restrita ao seu usuário, exceto no Windows, que ignora essa permissão) e, ao rodar `login`, aparece no histórico do seu terminal. Quem a tiver consegue baixar e apagar os seus backups. Não a cole em conversas, issues nem ferramentas de IA.
 
## Estado do projeto
 
Esta é a versão **MVP**, a mais simples que permite proteger várias pastas. **Ainda não há** agendamento de backups, retomada de um backup interrompido, envio de vários arquivos ao mesmo tempo nem proteção de pastas vazias, permissões e links simbólicos. A lista completa está em [Limitações do MVP](docs/functioning.md#limitações-do-mvp).
 
## Documentação
 
| Documento | Responde |
|---|---|
| 🗄️ [docs/functioning.md](docs/functioning.md) | O que o sistema faz e para quê? |
| 🔌 [docs/protocol.md](docs/protocol.md) | Como o cliente e o servidor conversam? |
| 🏗️ [docs/architecture.md](docs/architecture.md) | Com o que o cliente é feito e onde fica cada coisa? |
| 🤝 [CONTRIBUTING.md](CONTRIBUTING.md) | Como escrevo, testo e envio código neste projeto? |
