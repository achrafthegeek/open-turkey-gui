# Open Turkey

Bloqueador de produtividade para Linux via linha de comando (CLI) + serviço `systemd`.

Organiza o bloqueio em **blocos** (grupos nomeados) de **sites** (domínios) e
**apps** (nomes de processos). Ao ativar um bloco, um daemon systemd garante
continuamente que as camadas de bloqueio estejam aplicadas.

## Build

```bash
export PATH="/usr/local/go/bin:$PATH"
make build            # CGO_ENABLED=0 go build -o open-turkey ./cmd/open-turkey
sudo ./install.sh     # compila + instala binário, wrapper, sudoers, systemd e DB
```

Build sem CGo porque o driver SQLite é `modernc.org/sqlite` (Go puro). Para
verificar a compilação inteira: `CGO_ENABLED=0 go build ./...` e `go test ./...`.

GUI (opcional, módulo Go separado em `gui/`, precisa de CGo + npm + GTK4/WebKitGTK 6.0):

```bash
make gui                       # npm ci + vite build + go build -tags production
sudo ./install.sh --with-gui   # instala também a GUI, .desktop, ícone e autostart
```

Desenvolver a GUI sem root (daemon falso, não toca no sistema):

```bash
OPEN_TURKEY_SOCKET=$XDG_RUNTIME_DIR/ot-dev.sock ./open-turkey daemon --dry-run --db /tmp/ot-dev.db
OPEN_TURKEY_SOCKET=$XDG_RUNTIME_DIR/ot-dev.sock ./open-turkey-gui
```

(O caminho do socket Unix tem limite de 108 bytes — use um caminho curto.)

## Arquitetura

- **Entrypoint** (`cmd/open-turkey/main.go`): enxuto, só delega a `cli.Execute()`.
- **Core** (`internal/core/`): TODAS as regras de negócio (start/stop/lock/unlock,
  timers, agendamentos, validação de nomes de apps). CLI e API chamam o core;
  não duplique regras nos comandos. As camadas ficam atrás da interface
  `Enforcer` (`SystemEnforcer` real, `LogEnforcer` para `--dry-run`, fakes nos testes).
- **CLI** (`internal/cli/`): comandos Cobra finos sobre o core. `block.go` (CRUD),
  `control.go` (`start`/`stop`/`unlock`/`status`), `schedule.go`
  (`block schedule add|list|remove`). O CLI fala direto com o DB (funciona
  com o daemon parado).
- **API** (`internal/api/`): HTTP/JSON no socket `/run/open-turkey/api.sock`
  (modo 0666, UID do chamador logado via SO_PEERCRED). Desafios de unlock são
  gerados e verificados no daemon (em memória, uso único, 15 min).
- **Pacotes públicos** (`pkg/`): `model` (tipos e códigos de erro da API),
  `client` (cliente Go da API), `apps` (apps rodando / instalados para o seletor
  da GUI). Ficam em `pkg/` porque a GUI é outro módulo e não importa `internal/`.
- **GUI** (`gui/`): Wails v3 (GTK4 + WebKitGTK 6.0) + Svelte 5/TypeScript em
  `gui/frontend/`. `service.go` expõe métodos ao JS (`main.GUI.<Método>`),
  consulta o status a cada 2s (evento `status`) e alimenta a bandeja (`tray.go`).
  Erros chegam ao JS como `error.cause = {code, message}`; o texto em inglês
  sai de `frontend/src/lib/errors.ts` (as mensagens do daemon são em português).
- **Camadas de bloqueio** (`internal/blocker/`): `/etc/hosts`, firewall iptables,
  políticas de navegador (Firefox/Chrome/Chromium) e kill de processos.
- **Daemon** (`internal/daemon/`): serviço systemd; a cada 5s chama
  `core.Enforce()` (expira timers, dispara agendamentos, reaplica camadas
  alteradas manualmente) e atende a API.
- **DB** (`internal/db/`): SQLite em `/var/lib/open-turkey/open-turkey.db` (WAL).
  Migrações versionadas via `PRAGMA user_version` em `migrate()`; datas novas
  são TEXT em UTC (`timeFormat`). Erros classificados com `ErrNotFound`/`ErrConflict`.
- **Lock** (`internal/lock/`): desafio de digitação que trava a desativação de um
  bloco (`--lock`), criando atrito contra desativação impulsiva.

## Instalação no sistema

`make install` copia tudo para fora do diretório-fonte: binário real em
`/usr/local/bin/open-turkey-bin`, wrapper `open-turkey` (faz `exec sudo`), regra
em `/etc/sudoers.d/open-turkey`, unidade `open-turkey.service` e o DB em
`/var/lib/open-turkey/`. O programa instalado não depende da pasta do projeto.
`make install-gui` instala `/usr/local/bin/open-turkey-gui`, o `.desktop`
(`io.github.openturkey.OpenTurkey`, igual ao app id do Wayland), o ícone e o
autostart em `/etc/xdg/autostart/` (inicia com `--tray`).

## Comandos

Uso e exemplos completos no `README.md`. Resumo:
`block create|add-site|add-app|remove-site|remove-app|list|info|remove`,
`block schedule add|list|remove`, `start [--lock] [--lock-chars N] [--for 1h]`,
`stop`, `unlock`, `status`.
