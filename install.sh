#!/bin/bash
# =============================================================================
# Open Turkey - Script de Instalacao
# Bloqueador de produtividade para Linux
#
# Este script automatiza a compilacao e instalacao do Open Turkey.
# Deve ser executado como root (ou via sudo).
# =============================================================================

set -euo pipefail

# --- Opcoes ---
#   --with-gui   tambem compila e instala a interface grafica (open-turkey-gui)
WITH_GUI=0
for arg in "$@"; do
    case "$arg" in
        --with-gui) WITH_GUI=1 ;;
        -h|--help)
            echo "Uso: sudo ./install.sh [--with-gui]"
            exit 0
            ;;
        *)
            echo "Opcao desconhecida: $arg (use --with-gui ou --help)"
            exit 1
            ;;
    esac
done

# --- Verifica se o script esta sendo executado como root ---
# O Open Turkey precisa de privilegios de root para:
#   - copiar o binario para /usr/local/bin
#   - instalar o servico do systemd
#   - criar o diretorio do banco de dados
if [ "$(id -u)" -ne 0 ]; then
    echo "Erro: este script precisa ser executado como root."
    echo "Uso: sudo ./install.sh"
    exit 1
fi

# --- Navega ate o diretorio do projeto ---
# Garante que os comandos make encontrem o Makefile
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
cd "$SCRIPT_DIR"

# --- Compila o binario ---
echo "==> Etapa 1/2: Compilando o Open Turkey..."
make build

# --- Instala o binario, servico e configura o systemd ---
echo "==> Etapa 2/2: Instalando o Open Turkey..."
make install

# --- GUI (opcional) ---
if [ "$WITH_GUI" -eq 1 ]; then
    echo "==> GUI: verificando dependencias..."
    missing=0
    command -v npm >/dev/null 2>&1 || { echo "  - npm (Node.js) nao encontrado"; missing=1; }
    command -v pkg-config >/dev/null 2>&1 || { echo "  - pkg-config nao encontrado"; missing=1; }
    if command -v pkg-config >/dev/null 2>&1; then
        pkg-config --exists gtk4 || { echo "  - GTK4 (dev) nao encontrado (pkg-config gtk4)"; missing=1; }
        pkg-config --exists webkitgtk-6.0 || { echo "  - WebKitGTK 6.0 (dev) nao encontrado (pkg-config webkitgtk-6.0)"; missing=1; }
    fi
    if [ "$missing" -ne 0 ]; then
        echo "Erro: instale as dependencias acima e rode novamente com --with-gui."
        echo "(O CLI e o servico ja foram instalados normalmente.)"
        exit 1
    fi

    # A GUI e compilada como o usuario que chamou o sudo, para que
    # node_modules/ e o cache do Go nao fiquem pertencendo ao root.
    echo "==> GUI: compilando..."
    if [ -n "${SUDO_USER:-}" ] && [ "$SUDO_USER" != "root" ]; then
        sudo -H -u "$SUDO_USER" env "PATH=$PATH" make gui
    else
        make gui
    fi

    echo "==> GUI: instalando..."
    make install-gui
fi

# --- Mensagem de sucesso com instrucoes de uso ---
echo ""
echo "============================================="
echo "  Open Turkey instalado com sucesso!"
echo "============================================="
echo ""
echo "Comandos uteis:"
echo "  open-turkey block create <bloco>                 - Cria um bloco"
echo "  open-turkey block add-site <bloco> <dominios...> - Adiciona sites ao bloco"
echo "  open-turkey block remove-site <bloco> <dominios...> - Remove sites do bloco"
echo "  open-turkey start <bloco>                        - Ativa um bloco"
echo "  open-turkey stop <bloco>                         - Desativa um bloco (se nao estiver travado)"
echo "  open-turkey status                               - Exibe o status dos blocos"
echo ""
echo "  open-turkey start <bloco> --for 1h             - Ativa por um tempo determinado"
echo "  open-turkey block schedule add <bloco> --days mon-fri --from 09:00 --to 17:00"
echo ""
if [ "$WITH_GUI" -eq 1 ]; then
    echo "Interface grafica: abra 'Open Turkey' no menu de aplicativos"
    echo "  (ou rode: open-turkey-gui). Ela inicia na bandeja ao fazer login."
    echo ""
fi
echo "Gerenciamento do servico:"
echo "  systemctl status open-turkey   - Ver status do servico"
echo "  systemctl restart open-turkey  - Reiniciar o servico"
echo "  journalctl -u open-turkey -f   - Acompanhar logs em tempo real"
echo ""
