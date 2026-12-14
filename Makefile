# =============================================================================
# Open Turkey - Makefile
# Bloqueador de produtividade para Linux
# =============================================================================

# Nome do binario final (compilado pelo Go)
BINARY_NAME=open-turkey

# Nome do binario instalado no sistema
# Renomeamos para "open-turkey-bin" para separar o binario real
# do wrapper script que o usuario executa diretamente
BINARY_INSTALLED=open-turkey-bin

# Caminho de instalacao do binario
INSTALL_PATH=/usr/local/bin

# Caminho do arquivo sudoers que permite executar sem senha
# Usamos /etc/sudoers.d/ (diretorio de "drop-in") em vez de editar
# /etc/sudoers diretamente — assim a regra e isolada e facil de remover
SUDOERS_FILE=/etc/sudoers.d/open-turkey

# Caminho para instalar o arquivo de servico do systemd
SERVICE_PATH=/etc/systemd/system

# Diretorio para armazenar o banco de dados SQLite
DB_DIR=/var/lib/open-turkey

# Interface grafica (opcional). E um modulo Go separado (gui/) porque precisa
# de CGo (Wails + GTK4/WebKitGTK 6.0); o CLI continua compilando sem CGo.
GUI_BINARY=open-turkey-gui
APP_ID=io.github.openturkey.OpenTurkey
DESKTOP_DIR=/usr/share/applications
ICON_DIR=/usr/share/icons/hicolor/scalable/apps
AUTOSTART_DIR=/etc/xdg/autostart

# Inclui o Go instalado em /usr/local/go/bin no PATH
export PATH := /usr/local/go/bin:$(PATH)

# -------------------------------------------------------
# build: compila o binario
# Usa CGO_ENABLED=0 pois utilizamos modernc.org/sqlite
# (implementacao pura em Go, sem dependencia de CGo)
# -------------------------------------------------------
.PHONY: build
build:
	@echo ">> Compilando o $(BINARY_NAME)..."
	CGO_ENABLED=0 go build -o $(BINARY_NAME) ./cmd/open-turkey

# -------------------------------------------------------
# install: compila, copia o binario, instala o servico
#          do systemd, cria o diretorio do banco,
#          configura sudoers e cria o wrapper script
#
# Apos a instalacao, o usuario pode executar:
#   open-turkey start ...
# sem precisar digitar "sudo" nem senha.
# -------------------------------------------------------
.PHONY: install
install: build
	@echo ">> Instalando o binario real como $(BINARY_INSTALLED)..."
	# O binario real fica com outro nome para que o wrapper
	# script possa ocupar o nome "open-turkey"
	# Copiamos para um arquivo temporário e fazemos um rename atômico.
	# Isso evita erro "Área de texto ocupada" (ETXTBSY) quando o daemon
	# está executando o binário atual.
	tmp="$(INSTALL_PATH)/.$(BINARY_INSTALLED).tmp.$$"; \
	cp $(BINARY_NAME) "$$tmp"; \
	chmod 755 "$$tmp"; \
	mv -f "$$tmp" $(INSTALL_PATH)/$(BINARY_INSTALLED)

	@echo ">> Criando wrapper script em $(INSTALL_PATH)/$(BINARY_NAME)..."
	# O wrapper script e o que o usuario executa ao digitar "open-turkey".
	# Ele chama "sudo open-turkey-bin" por baixo dos panos.
	# "exec" substitui o processo do shell pelo sudo, evitando um
	# processo intermediario desnecessario na arvore de processos.
	# "$$@" repassa todos os argumentos do usuario (ex: start, block, etc.)
	printf '#!/bin/bash\n\
# Wrapper script do Open Turkey\n\
# Chama o binario real (open-turkey-bin) com sudo, de forma transparente.\n\
# A regra em /etc/sudoers.d/open-turkey permite isso sem pedir senha.\n\
# "exec" substitui este processo pelo sudo — nao fica shell sobrando.\n\
exec sudo $(INSTALL_PATH)/$(BINARY_INSTALLED) "$$@"\n' > $(INSTALL_PATH)/$(BINARY_NAME)
	chmod 755 $(INSTALL_PATH)/$(BINARY_NAME)

	@echo ">> Configurando sudoers para execucao sem senha..."
	# Regra sudoers: permite que QUALQUER usuario execute open-turkey-bin
	# como root, sem precisar digitar senha.
	#   ALL ALL=(root) NOPASSWD: /usr/local/bin/open-turkey-bin
	#    |   |    |       |
	#    |   |    |       +-- nao pede senha
	#    |   |    +---------- executa como root
	#    |   +--------------- qualquer usuario
	#    +------------------- em qualquer host
	#
	# chmod 440: somente root e o grupo root podem ler o arquivo.
	# Isso e obrigatorio — o sudo recusa arquivos com permissoes abertas.
	printf 'ALL ALL=(root) NOPASSWD: $(INSTALL_PATH)/$(BINARY_INSTALLED)\n' > $(SUDOERS_FILE)
	chmod 440 $(SUDOERS_FILE)

	@echo ">> Instalando o servico do systemd..."
	cp systemd/open-turkey.service $(SERVICE_PATH)/open-turkey.service
	chmod 644 $(SERVICE_PATH)/open-turkey.service

	@echo ">> Criando diretorio do banco de dados em $(DB_DIR)..."
	mkdir -p $(DB_DIR)

	@echo ">> Habilitando e iniciando o servico..."
	systemctl daemon-reload
	systemctl enable open-turkey.service
	systemctl start open-turkey.service

	@echo ">> Instalacao concluida com sucesso!"

# -------------------------------------------------------
# gui: compila a interface grafica (open-turkey-gui)
#
# Requer: Node.js/npm, e as bibliotecas de desenvolvimento do
# GTK4 e do WebKitGTK 6.0 (pkg-config: gtk4 webkitgtk-6.0).
# Rode como usuario comum (nao como root): o npm cria node_modules/.
# -------------------------------------------------------
.PHONY: gui
gui:
	@echo ">> Compilando o frontend da GUI..."
	cd gui/frontend && npm ci && npm run build
	@echo ">> Compilando o $(GUI_BINARY)..."
	cd gui && CGO_ENABLED=1 go build -tags production -trimpath -ldflags "-s -w" -o ../$(GUI_BINARY) .

# -------------------------------------------------------
# install-gui: instala a GUI ja compilada (rode "make gui" antes),
#              o atalho no menu de aplicativos, o icone e o
#              autostart (inicia na bandeja ao fazer login)
# -------------------------------------------------------
.PHONY: install-gui
install-gui:
	@test -f $(GUI_BINARY) || { echo "Erro: $(GUI_BINARY) nao encontrado. Rode 'make gui' antes (como usuario comum)."; exit 1; }
	@echo ">> Instalando $(GUI_BINARY)..."
	tmp="$(INSTALL_PATH)/.$(GUI_BINARY).tmp.$$$$"; \
	cp $(GUI_BINARY) "$$tmp"; \
	chmod 755 "$$tmp"; \
	mv -f "$$tmp" $(INSTALL_PATH)/$(GUI_BINARY)
	install -Dm644 packaging/$(APP_ID).desktop $(DESKTOP_DIR)/$(APP_ID).desktop
	install -Dm644 packaging/$(APP_ID).svg $(ICON_DIR)/$(APP_ID).svg
	install -Dm644 packaging/open-turkey-gui-autostart.desktop $(AUTOSTART_DIR)/open-turkey-gui.desktop
	-gtk-update-icon-cache -q -t /usr/share/icons/hicolor 2>/dev/null
	-update-desktop-database -q $(DESKTOP_DIR) 2>/dev/null
	@echo ">> GUI instalada. Abra 'Open Turkey' no menu de aplicativos."

# -------------------------------------------------------
# uninstall: para o servico, desabilita, remove o binario
#            e o arquivo de servico do systemd
# -------------------------------------------------------
.PHONY: uninstall
uninstall:
	@echo ">> Parando o servico..."
	-systemctl stop open-turkey.service

	@echo ">> Desabilitando o servico..."
	-systemctl disable open-turkey.service

	@echo ">> Removendo o arquivo de servico..."
	rm -f $(SERVICE_PATH)/open-turkey.service
	systemctl daemon-reload

	@echo ">> Removendo o wrapper script e o binario real..."
	rm -f $(INSTALL_PATH)/$(BINARY_NAME)
	rm -f $(INSTALL_PATH)/$(BINARY_INSTALLED)

	@echo ">> Removendo regra sudoers..."
	rm -f $(SUDOERS_FILE)

	@echo ">> Removendo a GUI (se instalada)..."
	rm -f $(INSTALL_PATH)/$(GUI_BINARY)
	rm -f $(DESKTOP_DIR)/$(APP_ID).desktop
	rm -f $(ICON_DIR)/$(APP_ID).svg
	rm -f $(AUTOSTART_DIR)/open-turkey-gui.desktop

	@echo ">> Desinstalacao concluida com sucesso!"

# -------------------------------------------------------
# clean: remove artefatos de compilacao
# -------------------------------------------------------
.PHONY: clean
clean:
	@echo ">> Limpando artefatos de compilacao..."
	rm -f $(BINARY_NAME) $(GUI_BINARY)
	rm -rf gui/frontend/dist
	@echo ">> Limpeza concluida!"
