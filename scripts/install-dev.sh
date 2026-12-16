#! /bin/bash

# Set "echo -e" as default
shopt -s xpg_echo

# For CentOS 7 or older versions of Linux only
# - To make old gcc to allow declaring a vairiable inside a for loop.
# PANTS_PYTHON_NATIVE_CODE_CPP_FLAGS="-std=gnu99"

RED="\033[0;91m"
GREEN="\033[0;92m"
YELLOW="\033[0;93m"
BLUE="\033[0;94m"
CYAN="\033[0;96m"
WHITE="\033[0;97m"
LRED="\033[1;31m"
LGREEN="\033[1;32m"
LYELLOW="\033[1;33m"
LBLUE="\033[1;34m"
LCYAN="\033[1;36m"
LWHITE="\033[1;37m"
LG="\033[0;37m"
BOLD="\033[1m"
UNDL="\033[4m"
RVRS="\033[7m"
NC="\033[0m"
REWRITELN="\033[A\r\033[K"

readlinkf() {
  scripts/python.sh -c "import os,sys; print(os.path.realpath(os.path.expanduser(sys.argv[1])))" "${1}"
}

relpath() {
  scripts/python.sh -c "import os.path; print(os.path.relpath('$1','${2:-$PWD}'))"
}

sed_inplace() {
  # BSD sed and GNU sed implements the "-i" option differently.
  case "$OSTYPE" in
    darwin*) sed -i '' "$@" ;;
    bsd*) sed -i '' "$@" ;;
    *) sed -i "$@" ;;
  esac
}

trim() {
  echo "$1" | sed -e 's/^[[:space:]]*//g' -e 's/[[:space:]]*$//g'
}

# Prints a field of an example account in the seed files: seed_account <username> <field>
seed_account() {
  ./py -c '
import sys, yaml
username, field = sys.argv[1:3]
for user in yaml.safe_load(open(sys.argv[3] + "/manager/user/default.yaml"))["items"]:
    if user["username"] == username:
        print(user[field] if field in user else user["keypairs"][0][field])
' "$1" "$2" "$SEED_EXAMPLES_PATH"
}

enable_observability_in_toml() {
  # Flip "enabled = false" to "enabled = true" inside observability sections of
  # a component config. Sections enabled depend on the active flags:
  #   - --enable-observability  -> [pyroscope] and [otel]
  #   - --enable-telemetry      -> [otel] only
  # No-op when neither flag is active.
  local file="$1"
  local sections=""
  if [ $ENABLE_OBSERVABILITY -eq 1 ]; then
    sections="pyroscope otel"
  elif [ $ENABLE_TELEMETRY -eq 1 ]; then
    sections="otel"
  fi
  if [ -z "$sections" ]; then
    return
  fi
  if [ ! -f "$file" ]; then
    return
  fi
  python3 - "$file" $sections <<'PY'
import re, sys
path = sys.argv[1]
sections = sys.argv[2:]
with open(path) as f:
    text = f.read()
for section in sections:
    pat = re.compile(
        r"(\[" + section + r"\][^\[]*?)^enabled\s*=\s*false",
        re.MULTILINE | re.DOTALL,
    )
    text = pat.sub(r"\1enabled = true", text, count=1)
with open(path, "w") as f:
    f.write(text)
PY
}

usage() {
  echo "${GREEN}Backend.AI Development Setup${NC}: ${CYAN}Auto-installer Tool${NC}"
  echo ""
  echo "Installs the single-node development setup of Backend.AI from this"
  echo "semi-mono repository for the server-side components."
  echo ""
  echo "Changes in 22.06 or later:"
  echo ""
  echo "* Deprecated '-e/--env', '--install-path', '--python-version' options"
  echo "  as they are now deprecated because the working-copy directory"
  echo "  becomes the target installation path and identifies the"
  echo "  installation".
  echo "* '--server-branch' and '--client-branch' is now merged into a single"
  echo "  '--branch' option."
  echo ""
  echo "${LWHITE}USAGE${NC}"
  echo "  $0 ${LWHITE}[OPTIONS]${NC}"
  echo ""
  echo "${LWHITE}OPTIONS${NC}"
  echo "  ${LWHITE}-h, --help${NC}"
  echo "    Show this help message and exit"
  echo ""
  echo "  ${LWHITE}--show-guide${NC}"
  echo "    Show the guide generated after the installation"
  echo ""
  echo "  ${LWHITE}--enable-cuda${NC}"
  echo "    Install CUDA accelerator plugin and pull a"
  echo "    TensorFlow CUDA kernel for testing/demo."
  echo "    (default: false)"
  echo ""
  echo "  ${LWHITE}--enable-cuda-mock${NC}"
  echo "    Install CUDA accelerator mock plugin and pull a"
  echo "    TensorFlow CUDA kernel for testing/demo."
  echo "    (default: false)"
  echo ""
  echo "  ${LWHITE}--enable-cuda-mig-mock${NC}"
  echo "    Install CUDA accelerator mock plugin and pull a"
  echo "    TensorFlow CUDA kernel for testing/demo."
  echo "    (default: false)"
  echo ""
  echo "  ${LWHITE}--enable-rocm-mock${NC}"
  echo "    Install ROCm accelerator mock plugin and pull a"
  echo "    TensorFlow ROCm kernel for testing/demo."
  echo "    (default: false)"
  echo ""
  echo "  ${LWHITE}--enable-observability${NC}"
  echo "    Bring up the halfstack 'observability' Compose profile"
  echo "    (Prometheus, Grafana, OTel collector, Loki, Tempo, Pyroscope,"
  echo "    exporters) and enable Pyroscope / OTel in component configs."
  echo "    (default: false)"
  echo ""
  echo "  ${LWHITE}--enable-storage${NC}"
  echo "    Bring up the halfstack 'storage' Compose profile (MinIO)."
  echo "    (default: false)"
  echo ""
  echo "  ${LWHITE}--enable-telemetry / --disable-telemetry${NC}"
  echo "    Bring up the halfstack 'telemetry' Compose profile (OTel collector"
  echo "    + Loki) and enable [otel] in component configs. Default ON for the"
  echo "    dev install; pass --disable-telemetry to opt out. Implied by"
  echo "    --enable-observability."
  echo ""
  echo "  ${LWHITE}--randomize-credentials / --no-randomize-credentials${NC}"
  echo "    Generate random passwords and keys instead of the well-known development"
  echo "    defaults: etcd, PostgreSQL, Redis, Grafana and MinIO passwords, the"
  echo "    manager-agent RPC keypairs, and the passwords and API secret keys of the"
  echo "    example accounts. The values are kept in ${RANDOMIZED_PATH} and reused when"
  echo "    this script runs again. An installation that was made without them must be"
  echo "    removed with delete-dev.sh first."
  echo "    (default: true, except in the Codespaces phases)"
  echo ""
  echo "  ${LWHITE}--editable-webui${NC}"
  echo "    Install the webui as an editable repository under src/ai/backend/webui."
  echo "    If you are on the main branch, this will be automatically enabled."
  echo ""
  echo "  ${LWHITE}--postgres-port PORT${NC}"
  echo "    The port to bind the PostgreSQL container service."
  echo "    (default: 8101)"
  echo ""
  echo "  ${LWHITE}--redis-port PORT${NC}"
  echo "    The port to bind the Redis container service."
  echo "    (default: 8111)"
  echo ""
  echo "  ${LWHITE}--etcd-port PORT${NC}"
  echo "    The port to bind the etcd container service."
  echo "    (default: 8121)"
  echo ""
  echo "  ${LWHITE}--webserver-port PORT${NC}"
  echo "    The port to expose the web server."
  echo "    (default: 8090)"
  echo ""
  echo "  ${LWHITE}--manager-port PORT${NC}"
  echo "    The port to expose the manager API service."
  echo "    (default: 8091)"
  echo ""
  echo "  ${LWHITE}--agent-rpc-port PORT${NC}"
  echo "    The port for the manager-to-agent RPC calls."
  echo "    (default: 6011)"
  echo ""
  echo "  ${LWHITE}--agent-watcher-port PORT${NC}"
  echo "    The port for the agent's watcher service."
  echo "    (default: 6019)"
  echo ""
  echo "  ${LWHITE}--agent-backend mode${NC}"
  echo "    Mode for backend agent(docker, kubernetes)."
  echo "    (default: docker)"
  echo ""
  echo "  ${LWHITE}--ipc-base-path PATH${NC}"
  echo "    The base path for IPC sockets and shared temporary files."
  echo "    (default: /tmp/backend.ai/ipc)"
  echo ""
  echo "  ${LWHITE}--var-base-path PATH${NC}"
  echo "    The base path for shared data files."
  echo "    (default: ./var/lib/backend.ai)"
  echo ""
  echo "  ${LWHITE}--configure-ha${NC}"
  echo "    Configure HA dev environment."
  echo "    (default: false)"
}

show_error() {
  echo " "
  echo "${RED}[ERROR]${NC} ${LRED}$1${NC}"
}

show_warning() {
  echo " "
  echo "${LRED}[WARN]${NC} ${LYELLOW}$1${NC}"
}

show_info() {
  echo " "
  echo "${BLUE}[INFO]${NC} ${GREEN}$1${NC}"
}

show_note() {
  echo " "
  echo "${BLUE}[NOTE]${NC} $1"
}

show_important_note() {
  echo " "
  echo "${LRED}[NOTE]${NC} ${LYELLOW}$1${NC}"
}

show_guide() {
  show_note "Check out the default API keypairs and account credentials for local development and testing:"
  echo "  > ${WHITE}cat env-local-admin-api.sh${NC}"
  echo "  > ${WHITE}cat env-local-admin-session.sh${NC}"
  echo "  > ${WHITE}cat env-local-domainadmin-api.sh${NC}"
  echo "  > ${WHITE}cat env-local-domainadmin-session.sh${NC}"
  echo "  > ${WHITE}cat env-local-user-api.sh${NC}"
  echo "  > ${WHITE}cat env-local-user-session.sh${NC}"
  show_note "To apply the client config, source one of the configs like:"
  echo "  > ${WHITE}source env-local-user-session.sh${NC}"
  show_important_note "You should change your default admin API keypairs in any public/production setups!"
  show_note "How to run Backend.AI manager:"
  echo "  > ${WHITE}./backend.ai mgr start-server --debug${NC}"
  show_note "How to run Backend.AI agent:"
  echo "  > ${WHITE}./backend.ai ag start-server --debug${NC}"
  show_note "How to run Backend.AI storage-proxy:"
  echo "  > ${WHITE}./py -m ai.backend.storage.server${NC}"
  show_note "How to run Backend.AI web server (for ID/Password login and Web UI):"
  echo "  > ${WHITE}./py -m ai.backend.web.server${NC}"
  show_note "How to run Backend.AI app-proxy:"
  echo "  > ${WHITE}./backend.ai app-proxy-coordinator start-server --debug${NC}"
  echo "  > ${WHITE}./backend.ai app-proxy-worker start-server --debug${NC}"
  echo "  ${LRED}DO NOT source env-local-*.sh in the shell where you run the web server"
  echo "  to prevent misbehavior of the client used inside the web server.${NC}"
  show_info "How to run your first code:"
  echo "  > ${WHITE}./backend.ai --help${NC}"
  echo "  > ${WHITE}source env-local-admin-api.sh${NC}"
  echo "  > ${WHITE}./backend.ai run python -c \"print('Hello World\\!')\"${NC}"
  show_info "How to run docker-compose:"
  if [ ! -z "$docker_sudo" ]; then
    echo "  > ${WHITE}${docker_sudo} docker compose -f docker-compose.halfstack.current.yml up -d --wait ...${NC}"
  else
    echo "  > ${WHITE}docker compose -f docker-compose.halfstack.current.yml up -d --wait ...${NC}"
  fi
  if [ $EDITABLE_WEBUI -eq 1 ]; then
    show_info "How to run the editable checkout of webui:"
    echo "(Terminal 1)"
    echo "  > ${WHITE}cd src/ai/backend/webui; pnpm run build:d${NC}"
    echo "(Terminal 2)"
    echo "  > ${WHITE}cd src/ai/backend/webui; pnpm run server:d${NC}"
    echo "If you just run ${WHITE}./py -m ai.backend.web.server${NC}, it will use the local version compiled from the checked out source."
  fi
  show_info "Manual configuration for the client accessible hostname in various proxies"
  echo " "
  echo "If you use a VM for this development setup but access it from a web browser outside the VM or remote nodes,"
  echo "you must manually modify the following configurations to use an IP address or a DNS hostname"
  echo "that can be accessible from both the client SDK and the web browser."
  echo " "
  echo " - ${YELLOW}volumes/proxies/local/client_api${CYAN} etcd key${NC}"
  echo " - ${YELLOW}apiEndpoint${NC}, ${YELLOW}proxyURL${NC}, ${YELLOW}webServerURL${NC} of ${CYAN}src/ai/backend/webui/config.toml${NC}"
  echo " - ${YELLOW}PROXYBASEHOST${NC} of ${CYAN}src/ai/backend/webui/.env${NC}"
  echo " "
  echo "We recommend setting ${BOLD}/etc/hosts${NC}${WHITE} in both the VM and your web browser's host${NC} to keep a consistent DNS hostname"
  echo "of the storage-proxy's client API endpoint."
  echo " "
  echo "An example command to change the value of that key:"
  echo "  > ${WHITE}./backend.ai mgr etcd put volumes/proxies/local/client_api http://my-dev-machine:6021${NC}"
  echo "where /etc/hosts in the VM contains:"
  echo "  ${WHITE}127.0.0.1      my-dev-machine${NC}"
  echo "and where /etc/hosts in the web browser host contains:"
  echo "  ${WHITE}192.168.99.99  my-dev-machine${NC}"
  show_info "How to reset this setup:"
  echo "  > ${WHITE}$(dirname $0)/delete-dev.sh${NC}"
  echo "  ${LRED}This will delete all your database!${NC}"
  echo " "
}

# Prepare sudo command options
ORIG_USER=${USER:-$(logname)}
if [[ "$OSTYPE" == "linux-gnu" ]]; then
  ORIG_HOME=$(getent passwd "$ORIG_USER" | cut -d: -f6)
  if [ $(id -u) = "0" ]; then
    docker_sudo=''
    sudo=''
  else
    docker_sudo="sudo HOME=${ORIG_HOME} PATH=${ORIG_HOME}/.local/bin:${PATH} -E --"
    sudo="sudo HOME=${ORIG_HOME} PATH=${ORIG_HOME}/.local/bin:${PATH} -E --"
  fi
elif [[ "$OSTYPE" == "darwin"* ]]; then
  ORIG_HOME=$(id -P "$ORIG_USER" | cut -d: -f9)
  if [ $(id -u) = "0" ]; then
    docker_sudo=''
    sudo=''
  else
    docker_sudo=''  # not required for docker commands (Docker Desktop, OrbStack, etc.)
    sudo="sudo HOME=${ORIG_HOME} PATH=${ORIG_HOME}/.local/bin:${PATH} -E --"
  fi
else
  echo "Unsupported OSTYPE: $OSTYPE"
  exit 1
fi

# Detect distribution
KNOWN_DISTRO="(Debian|Ubuntu|RedHat|CentOS|openSUSE|Amazon|Arista|SUSE)"
DISTRO=$(lsb_release -d 2>/dev/null | grep -Eo $KNOWN_DISTRO  || grep -Eo $KNOWN_DISTRO /etc/issue 2>/dev/null || uname -s)

if [ $DISTRO = "Darwin" ]; then
  DISTRO="Darwin"
  STANDALONE_PYTHON_PLATFORM="apple-darwin"
elif [ -f /etc/debian_version -o "$DISTRO" == "Debian" -o "$DISTRO" == "Ubuntu" ]; then
  DISTRO="Debian"
  STANDALONE_PYTHON_PLATFORM="unknown-linux-gnu"
elif [ -f /etc/redhat-release -o "$DISTRO" == "RedHat" -o "$DISTRO" == "CentOS" -o "$DISTRO" == "Amazon" ]; then
  DISTRO="RedHat"
  STANDALONE_PYTHON_PLATFORM="unknown-linux-gnu"
elif [ -f /etc/system-release -o "$DISTRO" == "Amazon" ]; then
  DISTRO="RedHat"
  STANDALONE_PYTHON_PLATFORM="unknown-linux-gnu"
elif [ -f /usr/lib/os-release -o "$DISTRO" == "SUSE" ]; then
  DISTRO="SUSE"
  STANDALONE_PYTHON_PLATFORM="unknown-linux-gnu"
else
  show_error "Sorry, your host OS distribution is not supported by this script."
  show_info "Please send us a pull request or file an issue to support your environment!"
  exit 1
fi

show_info "Checking the uv installation..."
if ! command -v uv >/dev/null 2>&1; then
  curl -LsSf https://astral.sh/uv/install.sh | sh
  if [ $SHELL = "/bin/fish" ]; then
    source $HOME/.local/bin/env.fish
  else
    source $HOME/.local/bin/env
  fi
  show_info "uv is installed."
else
  show_info "uv is already installed."
fi

show_info "Checking the bootstrapper Python version..."
scripts/python.sh -c 'import sys; print(sys.version_info)'

ROOT_PATH="$(pwd)"
if [ ! -f "${ROOT_PATH}/BUILD_ROOT" ]; then
  show_error "BUILD_ROOT is not found!"
  echo "You are not on the root directory of the repository checkout."
  echo "Please \`cd\` there and run \`./scripts/install-dev.sh <args>\`"
  exit 1
fi
PLUGIN_PATH=$(relpath "${ROOT_PATH}/plugins")
HALFSTACK_VOLUME_PATH=$(relpath "${ROOT_PATH}/volumes")
PANTS_VERSION=$(scripts/pyscript.sh scripts/tomltool.py -f pants.toml get 'GLOBAL.pants_version')
PYTHON_VERSION=$(scripts/pyscript.sh scripts/tomltool.py -f pants.toml get 'python.interpreter_constraints[0]' | awk -F '==' '{print $2}')
NODE_VERSION=$(curl -sL https://raw.githubusercontent.com/lablup/backend.ai-webui/main/.nvmrc)

CURRENT_BRANCH=$(git rev-parse --abbrev-ref HEAD)

SHOW_GUIDE=0
ENABLE_CUDA=0
ENABLE_CUDA_MOCK=0
ENABLE_CUDA_MIG_MOCK=0
ENABLE_ROCM_MOCK=0
ENABLE_OBSERVABILITY=0
ENABLE_STORAGE=0
ENABLE_TELEMETRY=1  # default ON in dev install (override with --disable-telemetry)
CONFIGURE_HA=0
EDITABLE_WEBUI=0
POSTGRES_PORT="8101"
[[ "$@" =~ "configure-ha" ]] && REDIS_PORT="8210" || REDIS_PORT="8111"
[[ "$@" =~ "configure-ha" ]] && ETCD_PORT="8220" || ETCD_PORT="8121"

MANAGER_PORT="8091"
ACCOUNT_MANAGER_PORT="8099"
WEBSERVER_PORT="8090"
APPPROXY_COORDINATOR_PORT="10200"
APPPROXY_WORKER_PORT="10201"
APPPROXY_IMPL="port"  # frontend server mode ("port" or "traefik")
WSPROXY_PORT="5050"
AGENT_RPC_PORT="6011"
AGENT_WATCHER_PORT="6019"
AGENT_BACKEND="docker"
IPC_BASE_PATH="/tmp/backend.ai/ipc"
VAR_BASE_PATH=$(relpath "${ROOT_PATH}/var/lib/backend.ai")
VFOLDER_REL_PATH="vfroot/local"
LOCAL_STORAGE_PROXY="local"
# MUST be one of the real storage volumes
LOCAL_STORAGE_VOLUME="volume1"
CODESPACES_ON_CREATE=0
CODESPACES_POST_CREATE=0
CODESPACES=${CODESPACES:-"false"}
RANDOMIZE_CREDENTIALS=""  # empty: decided after parsing the options
ETCD_PASSWORD="develove"
POSTGRES_PASSWORD="develove"
APPPROXY_DB_PASSWORD="develove"
REDIS_PASSWORD="develove"
GRAFANA_PASSWORD="develove"
MINIO_ROOT_USER="minioadmin"
MINIO_ROOT_PASSWORD="minioadmin"
RANDOMIZED_PATH="tmp/randomized-credentials"
RANDOMIZED_CREDENTIALS_FILE="${RANDOMIZED_PATH}/credentials.env"
RPC_KEY_PATH="fixtures"  # replaced by "${RANDOMIZED_PATH}/rpc" when randomizing
SEED_EXAMPLES_PATH="seeds/examples"  # replaced by "${RANDOMIZED_PATH}/seeds-examples" when randomizing

# Only Used in HA mode
REDIS_MASTER_PORT="9500"
REDIS_SLAVE1_PORT="9501"
REDIS_SLAVE2_PORT="9502"
REDIS_SENTINEL1_PORT="9503"
REDIS_SENTINEL2_PORT="9504"
REDIS_SENTINEL3_PORT="9505"

while [ $# -gt 0 ]; do
  case $1 in
    -h | --help)           usage; exit 1 ;;
    --show-guide)          SHOW_GUIDE=1 ;;
    --python-version)      PYTHON_VERSION=$2; shift ;;
    --python-version=*)    PYTHON_VERSION="${1#*=}" ;;
    --enable-cuda)         ENABLE_CUDA=1 ;;
    --enable-cuda-mock)    ENABLE_CUDA_MOCK=1 ;;
    --enable-cuda-mig-mock) ENABLE_CUDA_MIG_MOCK=1 ;;
    --enable-rocm-mock)    ENABLE_ROCM_MOCK=1 ;;
    --enable-observability) ENABLE_OBSERVABILITY=1 ;;
    --enable-storage)      ENABLE_STORAGE=1 ;;
    --enable-telemetry)    ENABLE_TELEMETRY=1 ;;
    --disable-telemetry)   ENABLE_TELEMETRY=0 ;;
    --randomize-credentials) RANDOMIZE_CREDENTIALS=1 ;;
    --no-randomize-credentials) RANDOMIZE_CREDENTIALS=0 ;;
    --editable-webui)      EDITABLE_WEBUI=1 ;;
    --postgres-port)       POSTGRES_PORT=$2; shift ;;
    --postgres-port=*)     POSTGRES_PORT="${1#*=}" ;;
    --redis-port)          REDIS_PORT=$2; shift ;;
    --redis-port=*)        REDIS_PORT="${1#*=}" ;;
    --etcd-port)           ETCD_PORT=$2; shift ;;
    --etcd-port=*)         ETCD_PORT="${1#*=}" ;;
    --manager-port)         MANAGER_PORT=$2; shift ;;
    --manager-port=*)       MANAGER_PORT="${1#*=}" ;;
    --webserver-port)       WEBSERVER_PORT=$2; shift ;;
    --webserver-port=*)     WEBSERVER_PORT="${1#*=}" ;;
    --app-proxy-coordinator-port)    APPPROXY_COORDINATOR_PORT=$2; shift ;;
    --app-proxy-coordinator-port=*)  APPPROXY_COORDINATOR_PORT="${1#*=}" ;;
    --app-proxy-worker-port)         APPPROXY_WORKER_PORT=$2; shift ;;
    --app-proxy-worker-port=*)       APPPROXY_WORKER_PORT="${1#*=}" ;;
    --app-proxy-impl)                APPPROXY_IMPL=$2; shift ;;
    --app-proxy-impl=*)              APPPROXY_IMPL="${1#*=}" ;;
    --agent-rpc-port)       AGENT_RPC_PORT=$2; shift ;;
    --agent-rpc-port=*)     AGENT_RPC_PORT="${1#*=}" ;;
    --agent-watcher-port)   AGENT_WATCHER_PORT=$2; shift ;;
    --agent-watcher-port=*) AGENT_WATCHER_PORT="${1#*=}" ;;
    --ipc-base-path)        IPC_BASE_PATH=$2; shift ;;
    --ipc-base-path=*)      IPC_BASE_PATH="${1#*=}" ;;
    --var-base-path)        VAR_BASE_PATH=$2; shift ;;
    --var-base-path=*)      VAR_BASE_PATH="${1#*=}" ;;
    --codespaces-on-create) CODESPACES_ON_CREATE=1 ;;
    --codespaces-post-create) CODESPACES_POST_CREATE=1 ;;
    --agent-backend)        AGENT_BACKEND=$2; shift ;;
    --agent-backend=*)      AGENT_BACKEND="${1#*=}" ;;
    --configure-ha)         CONFIGURE_HA=1 ;;
    *)
      echo "Unknown option: $1"
      echo "Run '$0 --help' for usage."
      exit 1
  esac
  shift
done

if [ $CODESPACES_ON_CREATE -eq 1 ] || [ $CODESPACES_POST_CREATE -eq 1 ]; then
  # The two phases run in separate processes and would not share the generated values.
  if [ "$RANDOMIZE_CREDENTIALS" = "1" ]; then
    echo "--randomize-credentials cannot be combined with the Codespaces phases, which run in separate processes."
    exit 1
  fi
  RANDOMIZE_CREDENTIALS=0
fi
RANDOMIZE_CREDENTIALS=${RANDOMIZE_CREDENTIALS:-1}

# Build the docker compose --profile flags from the ENABLE_* booleans now,
# right after argument parsing, so every code path (including Codespaces
# post-create that skips setup_environment) sees a consistent value.
HALFSTACK_PROFILE_ARGS=""
if [ $ENABLE_OBSERVABILITY -eq 1 ]; then
  # observability profile already includes the telemetry services
  HALFSTACK_PROFILE_ARGS="${HALFSTACK_PROFILE_ARGS} --profile observability"
elif [ $ENABLE_TELEMETRY -eq 1 ]; then
  HALFSTACK_PROFILE_ARGS="${HALFSTACK_PROFILE_ARGS} --profile telemetry"
fi
if [ $ENABLE_STORAGE -eq 1 ]; then
  HALFSTACK_PROFILE_ARGS="${HALFSTACK_PROFILE_ARGS} --profile storage"
fi

if [ "$CURRENT_BRANCH" = "main" ]; then
  EDITABLE_WEBUI=1  # auto-enable if we're on the main branch
fi

install_brew() {
  case $DISTRO in
  Darwin)
    if ! type "brew" > /dev/null 2>&1; then
      show_info "try to support auto-install on macOS using Homebrew."
      /usr/bin/ruby -e "$(curl -fsSL https://raw.githubusercontent.com/Homebrew/install/master/install)"
    fi
  esac
}

install_script_deps() {
  case $DISTRO in
  Debian)
    $sudo apt-get update
    $sudo apt-get install -y git jq gcc make g++
    ;;
  RedHat)
    $sudo yum clean expire-cache  # next yum invocation will update package metadata cache
    $sudo yum install -y git jq gcc make gcc-c++
    ;;
  SUSE)
    $sudo zypper update
    $sudo zypper install -y git jq gcc make gcc-c++
    ;;
  Darwin)
    if ! type "brew" >/dev/null 2>&1; then
      show_error "brew is not available!"
      show_info "Sorry, we only support auto-install on macOS using Homebrew. Please install it and try again."
      install_brew
    fi
    brew update
    brew install jq
    # Having Homebrew means that the user already has git.
    ;;
  esac
}

install_git_lfs() {
  case $DISTRO in
  Debian)
    $sudo apt-get install -y git-lfs
    ;;
  RedHat)
    curl -s https://packagecloud.io/install/repositories/github/git-lfs/script.rpm.sh | $sudo bash
    $sudo yum install -y git-lfs
    ;;
  SUSE)
    $sudo zypper install -y git-lfs
    ;;
  Darwin)
    brew install git-lfs
    ;;
  esac
  git lfs install
}

install_system_pkg() {
  # accepts three args: Debian-style name, RedHat-style name, and Homebrew-style name
  case $DISTRO in
  Debian)
    $sudo apt-get install -y $1
    ;;
  RedHat)
    $sudo yum install -y $2
    ;;
  SUSE)
    $sudo zypper install -y $2
    ;;
  Darwin)
    brew install $3
  esac
}

install_node() {
  # Set NVM_DIR first, but respect any pre-existing value
  if [ -z "${NVM_DIR-}" ]; then
    NVM_DIR="$([ -z "${XDG_CONFIG_HOME-}" ] && printf %s "${HOME}/.nvm" || printf %s "${XDG_CONFIG_HOME}/nvm")"
  fi
  export NVM_DIR

  # Check if NVM is already installed by checking the directory and nvm.sh
  if [ ! -d "$NVM_DIR" ] || [ ! -s "$NVM_DIR/nvm.sh" ]; then
    show_info "Installing latest version of NVM..."
    curl -o- https://raw.githubusercontent.com/nvm-sh/nvm/v0.39.5/install.sh | bash
  fi

  # Always source nvm.sh to ensure it's loaded in the current shell
  if [ -s "$NVM_DIR/nvm.sh" ]; then
    show_info "Loading NVM..."
    # Use --no-use flag to prevent automatic version switching from .nvmrc
    # This avoids exit code 3 when the version specified in .nvmrc is not installed
    # See: https://github.com/nvm-sh/nvm/issues/1985
    \. "$NVM_DIR/nvm.sh" --no-use
  else
    show_error "NVM installation failed - nvm.sh not found"
    return 1
  fi

  # Check if the required Node.js version is already installed
  # Use grep pattern to match only installed versions (starting with whitespace)
  # to avoid false positives from LTS aliases like "lts/krypton -> v24.11.1 (-> N/A)"
  set +e  # Temporarily disable exit on error for the version check
  nvm list 2>/dev/null | grep -qE "^[[:space:]]+v${NODE_VERSION}\."
  local version_installed=$?
  set -e  # Re-enable exit on error

  if [ $version_installed -eq 0 ]; then
    show_info "Node.js v${NODE_VERSION} is already installed, setting as active version..."
    nvm use $NODE_VERSION
  else
    show_info "Installing Node.js v${NODE_VERSION} via NVM..."
    nvm install $NODE_VERSION
    nvm use $NODE_VERSION
  fi
}

install_python() {
  uv python install "${PYTHON_VERSION}"
  if [ $? -ne 0 ]; then
    show_error "Installing the Python version ${PYTHON_VERSION} via uv has failed."
    show_note "${PYTHON_VERSION} may not be available in your current installation of uv."
    show_note "Please update uv with \`uv self update\` or lower PYTHON_VERSION in install-dev.sh script."
    exit 1
  fi
  PYTHON_BIN=$(uv python find --managed-python "${PYTHON_VERSION}")
}

install_git_hooks() {
  local magic_str="monorepo standard pre-commit hook"
  if [ -f .git/hooks/pre-commit ]; then
    grep -Fq "$magic_str" .git/hooks/pre-commit
    if [ $? -eq 0 ]; then
      :
    else
      echo "" >> .git/hooks/pre-commit
      cat scripts/pre-commit >> .git/hooks/pre-commit
    fi
  else
    cp scripts/pre-commit .git/hooks/pre-commit
    chmod +x .git/hooks/pre-commit
  fi
  local magic_str="monorepo standard pre-push hook"
  if [ -f .git/hooks/pre-push ]; then
    grep -Fq "$magic_str" .git/hooks/pre-push
    if [ $? -eq 0 ]; then
      :
    else
      echo "" >> .git/hooks/pre-push
      cat scripts/pre-push >> .git/hooks/pre-push
    fi
  else
    cp scripts/pre-push .git/hooks/pre-push
    chmod +x .git/hooks/pre-push
  fi
}

check_python() {
  local _pyprefix=$("$PYTHON_BIN" -c 'import sys; print(sys.prefix, end="")')
  "$PYTHON_BIN" -c 'import ssl' > /dev/null 2>&1 /dev/null
  if [ $? -ne 0 ]; then
    show_error "Your Python (prefix: ${_pyprefix}) is missing SSL support. Please reinstall or rebuild it."
    exit 1
  else
    echo "SSL support: ok"
  fi
  "$PYTHON_BIN" -c 'import lzma' > /dev/null 2>&1 /dev/null
  if [ $? -ne 0 ]; then
    show_error "Your Python (prefix: ${_pyprefix}) is missing LZMA (XZ) support. Please reinstall or rebuild it."
    exit 1
  else
    echo "LZMA support: ok"
  fi
}

bootstrap_pants() {
  pants_local_exec_root=$($docker_sudo scripts/pyscript.sh scripts/check-docker.py --get-preferred-pants-local-exec-root)
  mkdir -p "$pants_local_exec_root"
  scripts/pyscript.sh scripts/tomltool.py -f .pants.rc set 'GLOBAL.local_execution_root_dir' "$pants_local_exec_root"
  # Let Pants use the uv-managed Python installed by install_python().
  scripts/pyscript.sh scripts/tomltool.py -f .pants.rc set 'python-bootstrap.search_path' "['$(dirname "$PYTHON_BIN")']"
  set +e
  if command -v pants &> /dev/null ; then
    echo "Pants system command is already installed."
  else
    case $DISTRO in
    Darwin)
      brew install pantsbuild/tap/pants
      ;;
    *)
      curl --proto '=https' --tlsv1.2 -fsSL https://static.pantsbuild.org/setup/get-pants.sh > /tmp/get-pants.sh
      bash /tmp/get-pants.sh
      if ! command -v pants &> /dev/null ; then
        $sudo ln -s $HOME/.local/bin/pants /usr/local/bin/pants
        show_note "Symlinked $HOME/.local/bin/pants from /usr/local/bin/pants as we could not find it from PATH..."
      fi
      ;;
    esac
  fi
  pants version
  if [ $? -eq 1 ]; then
    # If we can't find the prebuilt Pants package, then try the source installation.
    show_error "Cannot proceed the installation because Pants is not available for your platform!"
    exit 1
  fi
  set -e
}

install_editable_webui() {
  if ! command -v node &> /dev/null || [ "$(node -v | awk -F. '{print $1}' | sed 's/v//')" != "$NODE_VERSION" ]; then
    install_node
  fi
  if ! command -v pnpm &> /dev/null; then
    show_info "Installing pnpm..."
    npm install -g pnpm
  fi
  show_info "Installing editable version of Web UI..."
  if [ -d "./src/ai/backend/webui" ]; then
    echo "src/ai/backend/webui already exists, so running 'make clean' on it..."
    cd src/ai/backend/webui
    make clean
  else
    git clone https://github.com/lablup/backend.ai-webui ./src/ai/backend/webui
    cd src/ai/backend/webui
    cp configs/default.toml config.toml
    # The debug mode here is only for 'hard-core' debugging scenarios -- it changes lots of behaviors.
    # (e.g., separate debugging of Electron's renderer and main threads)
    sed_inplace "s@debug = true@debug = false@" config.toml
    # The webserver endpoint to use in the session mode.
    sed_inplace "s@#[[:space:]]*apiEndpoint =.*@apiEndpoint = "'"'"http://127.0.0.1:${WEBSERVER_PORT}"'"@' config.toml
    # webServerURL lets the electron app use the web UI contents from the server.
    # The server may be either a `npm run server:d` instance or a `./py -m ai.backend.web.server` instance.
    # In the former case, you may live-edit the webui sources while running them in the electron app.
    sed_inplace "s@webServerURL =.*@webServerURL = "'"'"http://127.0.0.1:${WEBSERVER_PORT}"'"@' config.toml
    sed_inplace "s@proxyURL =.*@proxyURL = "'"'"http://127.0.0.1:${WSPROXY_PORT}"'"@' config.toml
    echo "PROXYLISTENIP=0.0.0.0" >> .env
    echo "PROXYBASEHOST=localhost" >> .env
    echo "PROXYBASEPORT=${WSPROXY_PORT}" >> .env
  fi
  pushd ./packages/backend.ai-ui && pnpm install && popd
  pnpm i
  # The production Web UI build can exceed Node's ~2GB default old-space heap and
  # crash with "JavaScript heap out of memory" (exit code 134) on low-RAM machines
  # (e.g. WSL2). Scope a larger heap to the build only, so users don't have to
  # export NODE_OPTIONS globally before running this script. We append rather than
  # replace, so an explicit user NODE_OPTIONS (e.g. a higher --max-old-space-size)
  # still wins via Node's last-flag-wins rule.
  NODE_OPTIONS="${NODE_OPTIONS:-} --max-old-space-size=4096" make compile
  cd ../../../..
}

# BEGIN!

echo " "
echo "${LGREEN}Backend.AI one-line installer for developers${NC}"

if [ $SHOW_GUIDE -eq 1 ]; then
  show_guide
  exit 0
fi

# Check prerequisites
show_info "Checking prerequisites and script dependencies..."
install_script_deps
if [ $CODESPACES != "true" ] || [ $CODESPACES_ON_CREATE -eq 1 ]; then
  $docker_sudo scripts/pyscript.sh scripts/check-docker.py
  if [ $? -ne 0 ]; then
    exit 1
  fi
  # checking docker compose v2 -f flag
  if $(docker compose -f 2>&1 | grep -q 'unknown shorthand flag'); then
    show_error "When run as a user, 'docker compose' seems not to be a compatible version (v2)."
    show_info "Please check the following link: https://docs.docker.com/compose/install/ to install Docker Compose and its CLI plugin on ${HOME}/.docker/cli-plugins"
    exit 1
  fi
  if $(sudo docker compose -f 2>&1 | grep -q 'unknown shorthand flag'); then
    show_error "When run as the root, 'docker compose' seems not to be a compatible version (v2)"
    show_info "Please check the following link: https://docs.docker.com/compose/install/ to install Docker Compose and its CLI plugin on /usr/local/lib/docker/cli-plugins"
    exit 1
  fi
  if [ "$DISTRO" = "Darwin" ]; then
    echo "validating Docker Desktop mount permissions..."
    docker pull alpine:3.8 > /dev/null
    UV_PYTHON_DIR=$(uv python dir)
    docker run --rm -v "$UV_PYTHON_DIR:/root/vol" alpine:3.8 ls /root/vol > /dev/null 2>&1
    if [ $? -ne 0 ]; then
      # The exported virtualenvs link to the uv-managed Python,
      # so its installation directory must be mountable.
      show_error "You must allow mount of '$UV_PYTHON_DIR' in the File Sharing preference of the Docker Desktop app."
      exit 1
    fi
    docker run --rm -v "$ROOT_PATH:/root/vol" alpine:3.8 ls /root/vol > /dev/null 2>&1
    if [ $? -ne 0 ]; then
      show_error "You must allow mount of '$ROOT_PATH' in the File Sharing preference of the Docker Desktop app."
      exit 1
    fi
    echo "${REWRITELN}validating Docker Desktop mount permissions: ok"
  fi
fi

count=$(( ENABLE_CUDA_MIG_MOCK + ENABLE_CUDA_MOCK + ENABLE_CUDA + ENABLE_ROCM_MOCK ))
if [ $count -gt 1 ]; then
  show_error "You can't use multiple CUDA/ROCm plugins at once!"
  show_error "Please remove --enable-cuda, --enable-cuda-mock, --enable-cuda-mig-mock, --enable-rocm-mock flag to continue."
  exit 1
fi

wait_for_docker() {
  # Wait for Docker to start
  max_wait=60
  count=0

  if ! command -v docker &> /dev/null
  then
      echo "Docker could not be found. Exiting."
      exit 1
  fi

  until $docker_sudo docker info >/dev/null 2>&1
  do
      count=$((count+1))
      if [ "$count" -ge "$max_wait" ]; then
          echo "Timeout waiting for Docker to start. Exiting."
          exit 1
      fi
      echo "Waiting for Docker to launch..."
      sleep 1
  done
}

append_to_profiles() {
  script_content="$1"
  PROFILE_FILES=("zshrc" "bashrc" "profile" "bash_profile" "config/fish/config.fish")

  for PROFILE_FILE in "${PROFILE_FILES[@]}"; do
    FULL_PATH="${HOME}/.${PROFILE_FILE}"

    if [ -e "$FULL_PATH" ] && ! grep -qF "$script_content" "$FULL_PATH"; then
      echo "$script_content" >>"$FULL_PATH"
    fi
  done
}

install_rover_cli() {
  if command -v rover >/dev/null 2>&1; then
    echo "✓ Rover CLI is already installed: $(rover --version)"
    return 0
  fi

  curl -sSL https://rover.apollo.dev/nix/latest | sh

  rover_settings='# Apollo Rover Settings
export PATH="$HOME/.rover/bin:$PATH"
export APOLLO_ELV2_LICENSE=accept'

  append_to_profiles "$rover_settings"

  export PATH="$HOME/.rover/bin:$PATH"
  export APOLLO_ELV2_LICENSE=accept
}

setup_environment() {
  wait_for_docker
  if [ $RANDOMIZE_CREDENTIALS -eq 1 ] && ! have_saved_credentials; then
    check_fresh_install
  fi

  show_info "Setting additional git configs..."
  git config blame.ignoreRevsFile .git-blame-ignore-revs

  show_info "Checking and installing git lfs support..."
  install_git_lfs

  show_info "Ensuring checkout of LFS files..."
  git lfs pull

  show_info "Configuring the standard git hooks..."
  install_git_hooks

  show_info "Installing Rover CLI..."
  install_rover_cli

  show_info "Installing Python..."
  install_python

  show_info "Checking Python features..."
  check_python

  show_info "Bootstrapping the Pants build system..."
  bootstrap_pants

  set -e

  # Make directories
  show_info "Using the current working-copy directory as the installation path..."

  show_info "Creating the unified virtualenv for IDEs..."
  pants export \
    --resolve=python-default \
    --resolve=python-kernel \
    --resolve=towncrier
  # NOTE: Some resolves like pytest are not needed to be exported at this point
  # because pants will generate temporary resolves when actually running the test cases.

  show_info "Installing ruff, flake8 and ty into dist/devtools-venv for the editors and the git hooks..."
  ./ruff --version
  ./ty --version

  if [ $RANDOMIZE_CREDENTIALS -eq 1 ]; then
    prepare_random_credentials
  fi

  # Install postgresql, etcd packages via docker
  show_info "Creating docker compose configuration file for \"halfstack\"..."
  mkdir -p "$HALFSTACK_VOLUME_PATH"
  if [ $CONFIGURE_HA -eq 1 ]; then
    SOURCE_COMPOSE_PATH="docker-compose.halfstack-ha.yml"
    SOURCE_PROMETHEUS_PATH="configs/prometheus/prometheus-ha.yaml"
    SOURCE_GRAFANA_DASHBOARDS_PATH="configs/grafana/dashboards"
    SOURCE_GRAFANA_PROVISIONING_PATH="configs/grafana/provisioning"
    SOURCE_OTEL_COLLECTOR_CONFIG_PATH="configs/otel/otel-collector-config.yaml"
    SOURCE_LOKI_CONFIG_PATH="configs/loki/loki-config.yaml"
    SOURCE_TEMPO_CONFIG_PATH="configs/tempo/tempo-config.yaml"
    SOURCE_APOLLO_ROUTER_CONFIG_PATH="configs/graphql/gateway.config.ts"
    SOURCE_SUPERGRAPH_PATH="docs/manager/graphql-reference/supergraph.graphql"

    ./scripts/generate-graphql-schema.sh
    cp "${SOURCE_COMPOSE_PATH}" "docker-compose.halfstack.current.yml"
    cp "${SOURCE_PROMETHEUS_PATH}" "prometheus.yaml"
    cp -r "${SOURCE_GRAFANA_DASHBOARDS_PATH}" "grafana-dashboards"
    cp -r "${SOURCE_GRAFANA_PROVISIONING_PATH}" "grafana-provisioning"
    cp "${SOURCE_OTEL_COLLECTOR_CONFIG_PATH}" "otel-collector-config.yaml"
    cp "${SOURCE_LOKI_CONFIG_PATH}" "loki-config.yaml"
    cp "${SOURCE_TEMPO_CONFIG_PATH}" "tempo-config.yaml"
    cp "${SOURCE_APOLLO_ROUTER_CONFIG_PATH}" "gateway.config.ts"
    cp "${SOURCE_SUPERGRAPH_PATH}" "supergraph.graphql"
    sed_inplace "s/8100:5432/${POSTGRES_PORT}:5432/" "docker-compose.halfstack.current.yml"
    sed_inplace "s/8110:6379/${REDIS_PORT}:6379/" "docker-compose.halfstack.current.yml"
    sed_inplace "s/8120:2379/${ETCD_PORT}:2379/" "docker-compose.halfstack.current.yml"

    sed_inplace "s/\${REDIS_MASTER_PORT}/${REDIS_MASTER_PORT}/g" "docker-compose.halfstack.current.yml"
    sed_inplace "s/\${REDIS_SLAVE1_PORT}/${REDIS_SLAVE1_PORT}/g" "docker-compose.halfstack.current.yml"
    sed_inplace "s/\${REDIS_SLAVE2_PORT}/${REDIS_SLAVE2_PORT}/g" "docker-compose.halfstack.current.yml"
    sed_inplace "s/\${REDIS_SENTINEL1_PORT}/${REDIS_SENTINEL1_PORT}/g" "docker-compose.halfstack.current.yml"
    sed_inplace "s/\${REDIS_SENTINEL2_PORT}/${REDIS_SENTINEL2_PORT}/g" "docker-compose.halfstack.current.yml"
    sed_inplace "s/\${REDIS_SENTINEL3_PORT}/${REDIS_SENTINEL3_PORT}/g" "docker-compose.halfstack.current.yml"

    mkdir -p "./tmp/backend.ai-halfstack-ha/configs"

    sentinel01_cfg_path="./tmp/backend.ai-halfstack-ha/configs/sentinel01.conf"
    sentinel02_cfg_path="./tmp/backend.ai-halfstack-ha/configs/sentinel02.conf"
    sentinel03_cfg_path="./tmp/backend.ai-halfstack-ha/configs/sentinel03.conf"

    cp ./configs/redis/sentinel.conf $sentinel01_cfg_path
    cp ./configs/redis/sentinel.conf $sentinel02_cfg_path
    cp ./configs/redis/sentinel.conf $sentinel03_cfg_path

    sed_inplace "s/\${COMPOSE_PATH}/${ROOT_PATH//\//\\/}\/tmp\/backend\.ai-halfstack-ha\/configs\//g" "docker-compose.halfstack.current.yml"

    # Appends the given text to sentinel01.conf
    echo "" >> $sentinel01_cfg_path
    sed_inplace "s/REDIS_SENTINEL_SELF_HOST/sentinel01/g" "$sentinel01_cfg_path"
    sed_inplace "s/REDIS_PASSWORD/${REDIS_PASSWORD}/g" "$sentinel01_cfg_path"
    sed_inplace "s/REDIS_SENTINEL_SELF_PORT/9503/g" "$sentinel01_cfg_path"

    # Appends the given text to sentinel02.conf
    echo "" >> $sentinel02_cfg_path
    sed_inplace "s/REDIS_SENTINEL_SELF_HOST/sentinel02/g" "$sentinel02_cfg_path"
    sed_inplace "s/REDIS_PASSWORD/${REDIS_PASSWORD}/g" "$sentinel02_cfg_path"
    sed_inplace "s/REDIS_SENTINEL_SELF_PORT/9504/g" "$sentinel02_cfg_path"

    # Appends the given text to sentinel03.conf
    echo "" >> $sentinel03_cfg_path
    sed_inplace "s/REDIS_SENTINEL_SELF_HOST/sentinel03/g" "$sentinel03_cfg_path"
    sed_inplace "s/REDIS_PASSWORD/${REDIS_PASSWORD}/g" "$sentinel03_cfg_path"
    sed_inplace "s/REDIS_SENTINEL_SELF_PORT/9505/g" "$sentinel03_cfg_path"
    if [ $RANDOMIZE_CREDENTIALS -eq 1 ]; then
      for cfg in "$sentinel01_cfg_path" "$sentinel02_cfg_path" "$sentinel03_cfg_path"; do
        sed_inplace "s/develove/${REDIS_PASSWORD}/g" "$cfg"
      done
    fi

    # macOS only (BA-6289): Docker Desktop's bridge IPs aren't routable from the
    # host, so uncomment announce-hostnames to reach master/replicas by hostname
    # (node01-03) via /etc/hosts. Linux routes bridge IPs directly, so it stays
    # commented.
    if [ "$DISTRO" = "Darwin" ]; then
      sed_inplace "s/^# sentinel announce-hostnames yes/sentinel announce-hostnames yes/" "$sentinel01_cfg_path"
      sed_inplace "s/^# sentinel announce-hostnames yes/sentinel announce-hostnames yes/" "$sentinel02_cfg_path"
      sed_inplace "s/^# sentinel announce-hostnames yes/sentinel announce-hostnames yes/" "$sentinel03_cfg_path"
    fi
  else
    SOURCE_COMPOSE_PATH="docker-compose.halfstack-main.yml"
    SOURCE_PROMETHEUS_PATH="configs/prometheus/prometheus.yaml"
    SOURCE_GRAFANA_DASHBOARDS_PATH="configs/grafana/dashboards"
    SOURCE_GRAFANA_PROVISIONING_PATH="configs/grafana/provisioning"
    SOURCE_OTEL_COLLECTOR_CONFIG_PATH="configs/otel/otel-collector-config.yaml"
    SOURCE_LOKI_CONFIG_PATH="configs/loki/loki-config.yaml"
    SOURCE_TEMPO_CONFIG_PATH="configs/tempo/tempo-config.yaml"
    SOURCE_APOLLO_ROUTER_CONFIG_PATH="configs/graphql/gateway.config.ts"
    SOURCE_SUPERGRAPH_PATH="docs/manager/graphql-reference/supergraph.graphql"

    ./scripts/generate-graphql-schema.sh
    cp "${SOURCE_COMPOSE_PATH}" "docker-compose.halfstack.current.yml"
    cp "${SOURCE_PROMETHEUS_PATH}" "prometheus.yaml"
    cp -r "${SOURCE_GRAFANA_DASHBOARDS_PATH}" "grafana-dashboards"
    cp -r "${SOURCE_GRAFANA_PROVISIONING_PATH}" "grafana-provisioning"
    cp "${SOURCE_OTEL_COLLECTOR_CONFIG_PATH}" "otel-collector-config.yaml"
    cp "${SOURCE_LOKI_CONFIG_PATH}" "loki-config.yaml"
    cp "${SOURCE_TEMPO_CONFIG_PATH}" "tempo-config.yaml"
    cp "${SOURCE_APOLLO_ROUTER_CONFIG_PATH}" "gateway.config.ts"
    cp "${SOURCE_SUPERGRAPH_PATH}" "supergraph.graphql"
  fi

  sed_inplace "s/8100:5432/${POSTGRES_PORT}:5432/" "docker-compose.halfstack.current.yml"
  sed_inplace "s/8110:6379/${REDIS_PORT}:6379/" "docker-compose.halfstack.current.yml"
  sed_inplace "s/8120:2379/${ETCD_PORT}:2379/" "docker-compose.halfstack.current.yml"

  if [ $RANDOMIZE_CREDENTIALS -eq 1 ]; then
    randomize_compose_credentials "docker-compose.halfstack.current.yml"
  fi

  mkdir -p "${HALFSTACK_VOLUME_PATH}/postgres-data"
  mkdir -p "${HALFSTACK_VOLUME_PATH}/etcd-data"
  mkdir -p "${HALFSTACK_VOLUME_PATH}/redis-data"

  $docker_sudo docker compose -f "docker-compose.halfstack.current.yml" $HALFSTACK_PROFILE_ARGS pull

  show_info "Pre-pulling frequently used kernel images..."
  echo "NOTE: Other images will be downloaded from the docker registry when requested.\n"
  if [ "$(uname -m)" = "arm64" ] || [ "$(uname -m)" = "aarch64" ]; then
    $docker_sudo docker pull "cr.backend.ai/stable/python:3.13-ubuntu24.04-arm64"
  else
    $docker_sudo docker pull "cr.backend.ai/stable/python:3.13-ubuntu24.04-amd64"
  fi
}

random_secret() {
  scripts/python.sh -c "import secrets; print(secrets.token_hex(${1:-16}), end='')"
}

set_toml() {
  # set_toml <file> <dotted.key> <value>
  scripts/pyscript.sh scripts/tomltool.py -f "$1" set "$2" "$3"
}

have_saved_credentials() {
  [ -f "$RANDOMIZED_CREDENTIALS_FILE" ] && [ -d "${RANDOMIZED_PATH}/rpc" ] && [ -d "${RANDOMIZED_PATH}/seeds-examples" ]
}

check_fresh_install() {
  # The passwords are applied only when the data directories and the named volumes
  # (Grafana, MinIO) are initialized, so an existing installation cannot be re-keyed in place.
  local project=${COMPOSE_PROJECT_NAME:-$(basename "$PWD" | tr '[:upper:]' '[:lower:]' | tr -cd 'a-z0-9_-')}
  # The data directories belong to the container users, and the HA ones live under tmp/.
  if [ -f docker-compose.halfstack.current.yml ] \
      || [ -n "$($docker_sudo docker volume ls -q --filter "label=com.docker.compose.project=${project}")" ] \
      || [ -n "$($docker_sudo ls -A "${HALFSTACK_VOLUME_PATH}/postgres-data" "${HALFSTACK_VOLUME_PATH}/etcd-data" \
        tmp/backend.ai-halfstack-ha/postgres-data tmp/backend.ai-halfstack-ha/etcd01-data 2>/dev/null)" ]; then
    show_error "An existing installation without saved random credentials was found. Run $(dirname $0)/delete-dev.sh first, or pass --no-randomize-credentials to keep using its credentials."
    exit 1
  fi
}

prepare_random_credentials() {
  if have_saved_credentials; then
    show_info "Reusing the random credentials saved in ${RANDOMIZED_PATH}..."
    source "$RANDOMIZED_CREDENTIALS_FILE"
    RPC_KEY_PATH="${RANDOMIZED_PATH}/rpc"
    SEED_EXAMPLES_PATH="${RANDOMIZED_PATH}/seeds-examples"
    return
  fi
  show_info "Generating random credentials..."
  ETCD_PASSWORD=$(random_secret)
  POSTGRES_PASSWORD=$(random_secret)
  APPPROXY_DB_PASSWORD=$(random_secret)
  REDIS_PASSWORD=$(random_secret)
  GRAFANA_PASSWORD=$(random_secret)
  MINIO_ROOT_USER="minio-$(random_secret 4)"
  MINIO_ROOT_PASSWORD=$(random_secret)
  rm -rf "$RANDOMIZED_PATH"
  mkdir -p "$RANDOMIZED_PATH"
  chmod 700 "$RANDOMIZED_PATH"
  (
    umask 077
    for name in ETCD_PASSWORD POSTGRES_PASSWORD APPPROXY_DB_PASSWORD REDIS_PASSWORD GRAFANA_PASSWORD MINIO_ROOT_USER MINIO_ROOT_PASSWORD; do
      echo "${name}=${!name}"
    done > "$RANDOMIZED_CREDENTIALS_FILE"
  )
  RPC_KEY_PATH="${RANDOMIZED_PATH}/rpc"
  mkdir -p "$RPC_KEY_PATH"
  ./backend.ai mgr generate-rpc-keypair "$RPC_KEY_PATH" manager
  ./backend.ai mgr generate-rpc-keypair "$RPC_KEY_PATH" agent
  SEED_EXAMPLES_PATH="${RANDOMIZED_PATH}/seeds-examples"
  mkdir -p "$SEED_EXAMPLES_PATH"
  cp -R seeds/examples/. "$SEED_EXAMPLES_PATH"
  ./py -c '
import secrets, sys, yaml
path = sys.argv[1] + "/manager/user/default.yaml"
with open(path) as f:
    data = yaml.safe_load(f)
for user in data["items"]:
    user["password"] = secrets.token_urlsafe(12)
    for keypair in user.get("keypairs", []):
        keypair["secret_key"] = secrets.token_urlsafe(30)
with open(path, "w") as f:
    yaml.safe_dump(data, f, sort_keys=False)
' "$SEED_EXAMPLES_PATH"
}

randomize_compose_credentials() {
  local f="$1"
  sed_inplace "s/\(POSTGRES_PASSWORD[=:-]*\)develove/\1${POSTGRES_PASSWORD}/g" "$f"
  sed_inplace "s/\(DATA_SOURCE_PASS=\)develove/\1${POSTGRES_PASSWORD}/" "$f"
  sed_inplace "s/\(REDIS_PASSWORD[=:-]*\)develove/\1${REDIS_PASSWORD}/g" "$f"
  sed_inplace "s/\(GF_SECURITY_ADMIN_PASSWORD=\)develove/\1${GRAFANA_PASSWORD}/" "$f"
  sed_inplace "s/\(GRAFANA_PASSWORD=\)develove/\1${GRAFANA_PASSWORD}/" "$f"
  sed_inplace "s/\(MINIO_ROOT_USER=\)minioadmin/\1${MINIO_ROOT_USER}/" "$f"
  sed_inplace "s/\(MINIO_ROOT_PASSWORD=\)minioadmin/\1${MINIO_ROOT_PASSWORD}/" "$f"
  if [ $CONFIGURE_HA -eq 0 ]; then
    # The standalone Redis has no password in the template.
    sed_inplace "s/--appendonly yes/--appendonly yes --requirepass ${REDIS_PASSWORD}/" "$f"
    sed_inplace "s/valkey-cli ping/valkey-cli -a ${REDIS_PASSWORD} ping/" "$f"
    sed_inplace "s#redis://backendai-half-redis:6379#redis://:${REDIS_PASSWORD}@backendai-half-redis:6379#" "$f"
  fi
}

randomize_component_credentials() {
  set_toml ./manager.toml etcd.password "$ETCD_PASSWORD"
  set_toml ./manager.toml db.password "$POSTGRES_PASSWORD"
  set_toml ./manager.toml redis.password "$REDIS_PASSWORD"
  set_toml ./manager.toml manager.rpc-auth-manager-keypair "${RPC_KEY_PATH}/manager.key_secret"
  set_toml ./account-manager.toml etcd.password "$ETCD_PASSWORD"
  set_toml ./account-manager.toml db.password "$POSTGRES_PASSWORD"
  set_toml ./agent.toml etcd.password "$ETCD_PASSWORD"
  set_toml ./agent.toml redis.password "$REDIS_PASSWORD"
  set_toml ./agent.toml agent.rpc-auth-manager-public-key "${RPC_KEY_PATH}/manager.key"
  set_toml ./agent.toml agent.rpc-auth-agent-keypair "${RPC_KEY_PATH}/agent.key_secret"
  set_toml ./storage-proxy.toml etcd.password "$ETCD_PASSWORD"
  set_toml ./storage-proxy.toml redis.password "$REDIS_PASSWORD"
  set_toml ./app-proxy-coordinator.toml db.password "$APPPROXY_DB_PASSWORD"
  set_toml ./app-proxy-coordinator.toml redis.password "$REDIS_PASSWORD"
  set_toml ./app-proxy-worker.toml redis.password "$REDIS_PASSWORD"
  set_toml ./webserver.conf session.redis.password "$REDIS_PASSWORD"
  sed_inplace "s/postgres:develove@/postgres:${POSTGRES_PASSWORD}@/" ./alembic.ini ./alembic-accountmgr.ini
  sed_inplace "s/appproxy:develove@/appproxy:${APPPROXY_DB_PASSWORD}@/" ./alembic-appproxy.ini
}

enable_etcd_auth() {
  # The etcd image has no shell, so etcdctl runs through `docker compose exec`.
  local etcd_service="backendai-half-etcd"
  if [ $CONFIGURE_HA -eq 1 ]; then
    etcd_service="backendai-half-etcd-node01"
  fi
  local etcdctl="$docker_sudo docker compose -f docker-compose.halfstack.current.yml exec -T ${etcd_service} etcdctl"
  if $etcdctl auth status </dev/null 2>/dev/null | grep -q "Authentication Status: false"; then
    show_info "Enabling etcd authentication..."
    $etcdctl user add root --new-user-password=${ETCD_PASSWORD} </dev/null 2>/dev/null || true
    $etcdctl auth enable </dev/null
  fi
}

configure_backendai() {
  wait_for_docker
  show_info "Creating docker compose \"halfstack\"..."
  $docker_sudo docker compose -f "docker-compose.halfstack.current.yml" $HALFSTACK_PROFILE_ARGS up -d --wait
  $docker_sudo docker compose -f "docker-compose.halfstack.current.yml" $HALFSTACK_PROFILE_ARGS ps   # You should see containers here.
  enable_etcd_auth

  # Install rover cli for Supergraph generation
  install_rover_cli

  # Configure MinIO only when the storage halfstack profile is active.
  # The MinIO container is otherwise not running, so configure_minio would
  # fall back to default credentials and emit a warning.
  if [ $ENABLE_STORAGE -eq 1 ]; then
    source "$(dirname "$0")/configure-minio.sh"
    configure_minio "docker-compose.halfstack.current.yml"
  fi

  if [ $ENABLE_CUDA_MOCK -eq 1 ]; then
    cp "configs/accelerator/mock-accelerator.toml" mock-accelerator.toml
  fi

  if [ $ENABLE_CUDA_MIG_MOCK -eq 1 ]; then
    cp "configs/accelerator/cuda-mock-mig.toml" mock-accelerator.toml
  fi

  if [ $ENABLE_ROCM_MOCK -eq 1 ]; then
    cp "configs/accelerator/rocm-mock.toml" mock-accelerator.toml
  fi

  # configure manager
  show_info "Copy default configuration files to manager / agent root..."
  cp configs/manager/halfstack.toml ./manager.toml
  sed_inplace "s/num-proc = .*/num-proc = 1/" ./manager.toml
  sed_inplace "s/port = 8120/port = ${ETCD_PORT}/" ./manager.toml
  sed_inplace "s/port = 8100/port = ${POSTGRES_PORT}/" ./manager.toml
  sed_inplace "s/port = 8081/port = ${MANAGER_PORT}/" ./manager.toml
  sed_inplace "s@\(# \)\{0,1\}ipc-base-path = .*@ipc-base-path = "'"'"${IPC_BASE_PATH}"'"'"@" ./manager.toml
  cp configs/manager/halfstack.alembic.ini ./alembic.ini
  sed_inplace "s/localhost:8100/localhost:${POSTGRES_PORT}/" ./alembic.ini

  # Each component reads the Redis config only from its local config file.
  if [ $CONFIGURE_HA -eq 1 ]; then
    REDIS_TOML_CONFIG="sentinel = \"127.0.0.1:${REDIS_SENTINEL1_PORT},127.0.0.1:${REDIS_SENTINEL2_PORT},127.0.0.1:${REDIS_SENTINEL3_PORT}\"
service_name = \"mymaster\"
password = \"${REDIS_PASSWORD}\""
  else
    REDIS_TOML_CONFIG="addr = \"127.0.0.1:${REDIS_PORT}\""
  fi
  printf '\n[redis]\n%s\n' "$REDIS_TOML_CONFIG" >> ./manager.toml

  cp configs/manager/sample.etcd.volumes.json ./dev.etcd.volumes.json
  MANAGER_AUTH_KEY=$(scripts/python.sh -c 'import secrets; print(secrets.token_hex(32), end="")')
  sed_inplace "s/\"secret\": \"some-secret-shared-with-storage-proxy\"/\"secret\": \"${MANAGER_AUTH_KEY}\"/" ./dev.etcd.volumes.json
  sed_inplace "s/\"default_host\": .*$/\"default_host\": \"${LOCAL_STORAGE_PROXY}:${LOCAL_STORAGE_VOLUME}\",/" ./dev.etcd.volumes.json

  # configure account-manager
  show_info "Copy default configuration files to account-manager root..."
  cp configs/account-manager/halfstack.toml ./account-manager.toml
  sed_inplace "s/num-proc = .*/num-proc = 1/" ./account-manager.toml
  sed_inplace "s/port = 8120/port = ${ETCD_PORT}/" ./manager.toml
  sed_inplace "s/port = 8100/port = ${POSTGRES_PORT}/" ./account-manager.toml
  sed_inplace "s/port = 8081/port = ${ACCOUNT_MANAGER_PORT}/" ./account-manager.toml
  sed_inplace "s@\(# \)\{0,1\}ipc-base-path = .*@ipc-base-path = "'"'"${IPC_BASE_PATH}"'"'"@" ./account-manager.toml
  cp configs/account-manager/halfstack.alembic.ini ./alembic-accountmgr.ini
  sed_inplace "s/localhost:8100/localhost:${POSTGRES_PORT}/" ./alembic-accountmgr.ini

  # configure app-proxy
  # TODO: traefik mode option
  # TODO: support ha config
  show_info "Copy default configuration files to app-proxy root..."
  APPPROXY_API_SECRET=$(scripts/python.sh -c 'import secrets; print(secrets.token_urlsafe(32), end="")')
  APPPROXY_JWT_SECRET=$(scripts/python.sh -c 'import secrets; print(secrets.token_urlsafe(32), end="")')
  APPPROXY_PERMIT_HASH_SECRET=$(scripts/python.sh -c 'import secrets; print(secrets.token_urlsafe(32), end="")')
  cp configs/app-proxy-coordinator/halfstack.toml ./app-proxy-coordinator.toml
  sed_inplace "s/port = 8100/port = ${POSTGRES_PORT}/" ./app-proxy-coordinator.toml
  sed_inplace "s/port = 8110/port = ${REDIS_PORT}/" ./app-proxy-coordinator.toml
  sed_inplace "s/port = 10200/port = ${APPPROXY_COORDINATOR_PORT}/" ./app-proxy-coordinator.toml
  sed_inplace "s/api_secret = \"some_api_secret\"/api_secret = \"${APPPROXY_API_SECRET}\"/" ./app-proxy-coordinator.toml
  sed_inplace "s/jwt_secret = \"some_jwt_secret\"/jwt_secret = \"${APPPROXY_JWT_SECRET}\"/" ./app-proxy-coordinator.toml
  sed_inplace "s/secret = \"some_permit_hash_secret\"/secret = \"${APPPROXY_PERMIT_HASH_SECRET}\"/" ./app-proxy-coordinator.toml
  cp configs/app-proxy-coordinator/halfstack.alembic.ini ./alembic-appproxy.ini
  sed_inplace "s/localhost:8100/localhost:${POSTGRES_PORT}/" ./alembic-appproxy.ini
  cp configs/app-proxy-worker/halfstack.toml ./app-proxy-worker.toml
  sed_inplace "s/port = 8110/port = ${REDIS_PORT}/" ./app-proxy-worker.toml
  sed_inplace "s/port = 10201/port = ${APPPROXY_WORKER_PORT}/" ./app-proxy-worker.toml
  sed_inplace "s/api_secret = \"some_api_secret\"/api_secret = \"${APPPROXY_API_SECRET}\"/" ./app-proxy-worker.toml
  sed_inplace "s/jwt_secret = \"some_jwt_secret\"/jwt_secret = \"${APPPROXY_JWT_SECRET}\"/" ./app-proxy-worker.toml
  sed_inplace "s/secret = \"some_permit_hash_secret\"/secret = \"${APPPROXY_PERMIT_HASH_SECRET}\"/" ./app-proxy-worker.toml

  # In HA mode the app-proxy components must reach Redis through Sentinel (nothing
  # listens on the standalone REDIS_PORT). Comment out the standalone `addr` and
  # enable the Sentinel lines carried (commented) in the halfstack templates.
  if [ $CONFIGURE_HA -eq 1 ]; then
    for f in ./app-proxy-coordinator.toml ./app-proxy-worker.toml; do
      sed_inplace "s/^addr = { host = \"127.0.0.1\", port = ${REDIS_PORT} }/# addr = { host = \"127.0.0.1\", port = ${REDIS_PORT} }/" "$f"
      sed_inplace "s/# sentinel = \[/sentinel = [/" "$f"
      sed_inplace "s/# service_name = \"mymaster\"/service_name = \"mymaster\"/" "$f"
      sed_inplace "s/# password = \"develove\"/password = \"${REDIS_PASSWORD}\"/" "$f"
    done
  fi

  # configure agent
  cp configs/agent/halfstack.toml ./agent.toml
  if [ $RANDOMIZE_CREDENTIALS -eq 0 ] && [ ! -f fixtures/agent/agent.key_secret ]; then
    mkdir -p fixtures/agent
    ./backend.ai mgr generate-rpc-keypair fixtures/agent agent
  fi
  mkdir -p "$VAR_BASE_PATH"
  sed_inplace "s/port = 8120/port = ${ETCD_PORT}/" ./agent.toml
  sed_inplace "s/port = 6001/port = ${AGENT_RPC_PORT}/" ./agent.toml
  sed_inplace "s/port = 6009/port = ${AGENT_WATCHER_PORT}/" ./agent.toml
  sed_inplace "s@\(# \)\{0,1\}ipc-base-path = .*@ipc-base-path = "'"'"${IPC_BASE_PATH}"'"'"@" ./agent.toml
  sed_inplace "s@\(# \)\{0,1\}var-base-path = .*@var-base-path = "'"'"${VAR_BASE_PATH}"'"'"@" ./agent.toml

  # configure agent (container backend)
  if [ $AGENT_BACKEND = "k8s" ] || [ $AGENT_BACKEND = "kubernetes" ]; then
    sed_inplace "s/mode = \"docker\"/mode = \"kubernetes\"/" ./agent.toml
    sed_inplace "s/scratch-type = \"hostdir\"/scratch-type = \"k8s-nfs\"/" ./agent.toml
  elif [ $AGENT_BACKEND = "docker" ]; then
    sed '/scratch-nfs-/d' ./agent.toml > ./agent.toml.sed
    mv ./agent.toml.sed ./agent.toml
  fi
  sed_inplace "s@\(# \)\{0,1\}mount-path = .*@mount-path = "'"'"${ROOT_PATH}/${VFOLDER_REL_PATH}"'"'"@" ./agent.toml
  if [ $ENABLE_CUDA -eq 1 ]; then
    sed_inplace "s/# allow-compute-plugins =.*/allow-compute-plugins = [\"ai.backend.accelerator.cuda_open\"]/" ./agent.toml
  elif [ $ENABLE_CUDA_MOCK -eq 1 ]; then
    sed_inplace "s/# allow-compute-plugins =.*/allow-compute-plugins = [\"ai.backend.accelerator.mock\"]/" ./agent.toml
  elif [ $ENABLE_CUDA_MIG_MOCK -eq 1 ]; then
    sed_inplace "s/# allow-compute-plugins =.*/allow-compute-plugins = [\"ai.backend.accelerator.mock\"]/" ./agent.toml
  elif [ $ENABLE_ROCM_MOCK -eq 1 ]; then
    sed_inplace "s/# allow-compute-plugins =.*/allow-compute-plugins = [\"ai.backend.accelerator.mock\"]/" ./agent.toml
  else
    sed_inplace "s/# allow-compute-plugins =.*/allow-compute-plugins = []/" ./agent.toml
  fi

  # configure agent (dummy backend)
  cp configs/agent/sample-dummy-config.toml ./agent.dummy.toml

  # configure storage-proxy
  cp configs/storage-proxy/halfstack.toml ./storage-proxy.toml
  STORAGE_PROXY_RANDOM_KEY=$(scripts/python.sh -c 'import secrets; print(secrets.token_hex(32), end="")')
  sed_inplace "s/port = 2379/port = ${ETCD_PORT}/" ./storage-proxy.toml
  sed_inplace "s/secret = \"some-secret-private-for-storage-proxy\"/secret = \"${STORAGE_PROXY_RANDOM_KEY}\"/" ./storage-proxy.toml
  sed_inplace "s/secret = \"some-secret-shared-with-manager\"/secret = \"${MANAGER_AUTH_KEY}\"/" ./storage-proxy.toml
  sed_inplace "s@\(# \)\{0,1\}ipc-base-path = .*@ipc-base-path = "'"'"${IPC_BASE_PATH}"'"'"@" ./storage-proxy.toml
  # comment out all sample volumes
  sed_inplace "s/^\[volume\./# \[volume\./" ./storage-proxy.toml
  sed_inplace "s/^backend =/# backend =/" ./storage-proxy.toml
  sed_inplace "s/^path =/# path =/" ./storage-proxy.toml
  sed_inplace "s/^purity/# purity/" ./storage-proxy.toml
  sed_inplace "s/^netapp_/# netapp_/" ./storage-proxy.toml
  sed_inplace "s/^weka_/# weka_/" ./storage-proxy.toml
  sed_inplace "s/^gpfs_/# gpfs_/" ./storage-proxy.toml
  sed_inplace "s/^vast_/# vast_/" ./storage-proxy.toml
  # add LOCAL_STORAGE_VOLUME vfs volume
  echo "\n[volume.${LOCAL_STORAGE_VOLUME}]\nbackend = \"vfs\"\npath = \"${ROOT_PATH}/${VFOLDER_REL_PATH}\"" >> ./storage-proxy.toml

  # Configure storage-proxy MinIO settings only when the storage profile is
  # active; otherwise the [[artifact-storages]] placeholders stay in place.
  if [ $ENABLE_STORAGE -eq 1 ]; then
    configure_storage_proxy_minio "./storage-proxy.toml"
  fi

  for f in ./agent.toml ./storage-proxy.toml; do
    printf '\n[redis]\n%s\n' "$REDIS_TOML_CONFIG" >> "$f"
  done

  # configure webserver
  cp configs/webserver/halfstack.conf ./webserver.conf
  sed_inplace "s/https:\/\/api.backend.ai/http:\/\/127.0.0.1:${MANAGER_PORT}/" ./webserver.conf

  if [ $CONFIGURE_HA -eq 1 ]; then
    sed_inplace "s/addr = \"localhost:8111\"/# addr = \"localhost:8111\"/" ./webserver.conf
    sed_inplace "s/# password = \"mysecret\"/password = \"${REDIS_PASSWORD}\"/" ./webserver.conf
    sed_inplace "s/# service_name = \"mymaster\"/service_name = \"mymaster\"/" ./webserver.conf
    sed_inplace "s/# sentinel = \"127.0.0.1:9503,127.0.0.1:9504,127.0.0.1:9505\"/sentinel = \"127.0.0.1:9503,127.0.0.1:9504,127.0.0.1:9505\"/" ./webserver.conf
  else
    sed_inplace "s/addr = \"localhost:8111\"/addr = \"localhost:${REDIS_PORT}\"/" ./webserver.conf
  fi

  # install and configure webui
  if [ $EDITABLE_WEBUI -eq 1 ]; then
    install_editable_webui
    sed_inplace "s@\(#\)\{0,1\}static_path = .*@static_path = "'"src/ai/backend/webui/build/web"'"@" ./webserver.conf
  else
    webui_version=$(jq -r '.package + " (built at " + .buildDate + ", rev " + .revision + ")"' src/ai/backend/web/static/version.json)
    show_note "The currently embedded webui version: $webui_version"
  fi

  if [ "${CODESPACES}" = "true" ]; then
    $docker_sudo docker stop $($docker_sudo docker ps -q)
    $docker_sudo docker compose -f "docker-compose.halfstack.current.yml" $HALFSTACK_PROFILE_ARGS down
    $docker_sudo docker compose -f "docker-compose.halfstack.current.yml" $HALFSTACK_PROFILE_ARGS up -d --wait
  fi

  # Enable Pyroscope / OTel in component configs when --enable-observability was passed.
  enable_observability_in_toml ./manager.toml
  enable_observability_in_toml ./account-manager.toml
  enable_observability_in_toml ./agent.toml
  enable_observability_in_toml ./storage-proxy.toml
  enable_observability_in_toml ./app-proxy-coordinator.toml
  enable_observability_in_toml ./app-proxy-worker.toml
  enable_observability_in_toml ./webserver.conf

  if [ $RANDOMIZE_CREDENTIALS -eq 1 ]; then
    randomize_component_credentials
  fi

  # initialize the DB schema
  POSTGRES_CONTAINER_ID=$($docker_sudo docker compose -f "docker-compose.halfstack.current.yml" ps | grep "[-_]backendai-half-db[-_]1" | awk '{print $1}')

  show_info "Setting up databases... (core)"
  echo "(postgres container: ${POSTGRES_CONTAINER_ID})"
  ./backend.ai mgr schema oneshot
  # Apply any pending migrations for existing databases
  ./py -m alembic upgrade head

  ./backend.ai mgr seed apply seeds/manager ${SEED_EXAMPLES_PATH}/manager
  ./backend.ai mgr permissions provision
  # The example domain admins are granted roles that `permissions provision` creates.
  ./backend.ai mgr seed apply ${SEED_EXAMPLES_PATH}/domain_admin

  # Populate artifact registries only when the storage halfstack profile is
  # active; the example registry points at the local MinIO and depends on
  # the credentials produced by configure_minio.
  if [ $ENABLE_STORAGE -eq 1 ]; then
    TMP_ARTIFACT_REGISTRIES_JSON="/tmp/example-artifact-registries.json"
    cp fixtures/manager/example-artifact-registries.json "$TMP_ARTIFACT_REGISTRIES_JSON"
    sed_inplace "s/<access_key>/${MINIO_ACCESS_KEY}/g" "$TMP_ARTIFACT_REGISTRIES_JSON"
    sed_inplace "s/<secret_key>/${MINIO_SECRET_KEY}/g" "$TMP_ARTIFACT_REGISTRIES_JSON"
    ./backend.ai mgr fixture populate "$TMP_ARTIFACT_REGISTRIES_JSON"
    rm -f "$TMP_ARTIFACT_REGISTRIES_JSON"
  fi

  show_info "Setting up databases... (account-manager)"
  # TODO: add "schema oneshot" command for account-manager
  # ./py -m alembic -c alembic-accountmgr.ini upgrade head
  # TODO: populate fixtures

  show_info "Setting up databases... (app-proxy)"
  _psql_core="$docker_sudo docker exec -e PGPASSWORD=${POSTGRES_PASSWORD} $POSTGRES_CONTAINER_ID psql -U postgres -d backend -q"
  _psql_appproxy="$docker_sudo docker exec -e PGPASSWORD=${POSTGRES_PASSWORD} $POSTGRES_CONTAINER_ID psql -U postgres -d appproxy -q"
  $_psql_core -c "\
    DO \$\$
    BEGIN
       IF NOT EXISTS (SELECT FROM pg_catalog.pg_roles WHERE rolname = 'appproxy') THEN
          CREATE ROLE appproxy WITH LOGIN PASSWORD '${APPPROXY_DB_PASSWORD}';
       ELSE
          ALTER ROLE appproxy WITH LOGIN PASSWORD '${APPPROXY_DB_PASSWORD}';
       END IF;
    END
    \$\$;"
  $_psql_core -tc "SELECT 1 FROM pg_database WHERE datname = 'appproxy'" | grep -q 1 || $_psql_core -c "CREATE DATABASE appproxy"
  $_psql_core -c "GRANT ALL PRIVILEGES ON DATABASE appproxy TO appproxy;"
  $_psql_appproxy -c "GRANT ALL ON SCHEMA public TO appproxy;"
  # TODO: add "schema oneshot" command for app-proxy
  ./py -m alembic -c alembic-appproxy.ini upgrade head
  $_psql_core -c "\
    UPDATE scaling_groups SET \
    wsproxy_api_token = '${APPPROXY_API_SECRET}', \
    wsproxy_addr = 'http://localhost:${APPPROXY_COORDINATOR_PORT}' \
    WHERE name = 'default';"

  # Scan the container image registry
  show_info "Scanning the image registry..."
  ./backend.ai mgr image rescan cr.backend.ai
  if [ "$(uname -m)" = "arm64" ] || [ "$(uname -m)" = "aarch64" ]; then
    ./backend.ai mgr image alias python "cr.backend.ai/stable/python:3.13-ubuntu24.04-arm64" aarch64
  else
    ./backend.ai mgr image alias python "cr.backend.ai/stable/python:3.13-ubuntu24.04-amd64" x86_64
  fi

  # Virtual folder setup
  VFOLDER_VERSION="3"
  VFOLDER_VERSION_TXT="version.txt"
  show_info "Setting up virtual folder..."
  mkdir -p "${ROOT_PATH}/${VFOLDER_REL_PATH}"
  echo "${VFOLDER_VERSION}" > "${ROOT_PATH}/${VFOLDER_REL_PATH}/${VFOLDER_VERSION_TXT}"
  ./backend.ai mgr etcd put-json volumes "./dev.etcd.volumes.json"
  mkdir -p scratches
  ALL_VFOLDER_HOST_PERM='["create-vfolder","modify-vfolder","delete-vfolder","mount-in-session","upload-file","download-file","invite-others","set-user-specific-permission"]'
  $_psql_core -c "UPDATE domains SET allowed_vfolder_hosts = '{\"${LOCAL_STORAGE_PROXY}:${LOCAL_STORAGE_VOLUME}\": ${ALL_VFOLDER_HOST_PERM}}';"
  $_psql_core -c "UPDATE groups SET allowed_vfolder_hosts = '{\"${LOCAL_STORAGE_PROXY}:${LOCAL_STORAGE_VOLUME}\": ${ALL_VFOLDER_HOST_PERM}}';"
  $_psql_core -c "UPDATE keypair_resource_policies SET allowed_vfolder_hosts = '{\"${LOCAL_STORAGE_PROXY}:${LOCAL_STORAGE_VOLUME}\": ${ALL_VFOLDER_HOST_PERM}}';"
  $_psql_core -c "UPDATE vfolders SET host = '${LOCAL_STORAGE_PROXY}:${LOCAL_STORAGE_VOLUME}' WHERE host='${LOCAL_STORAGE_VOLUME}';"

  # Client backend endpoint configuration shell script
  CLIENT_ADMIN_CONF_FOR_API="env-local-admin-api.sh"
  CLIENT_ADMIN_CONF_FOR_SESSION="env-local-admin-session.sh"
  echo "# Directly access to the manager using API keypair (admin)" > "${CLIENT_ADMIN_CONF_FOR_API}"
  echo "export BACKEND_ENDPOINT=http://127.0.0.1:${MANAGER_PORT}/" >> "${CLIENT_ADMIN_CONF_FOR_API}"
  echo "export BACKEND_ACCESS_KEY=$(seed_account admin access_key)" >> "${CLIENT_ADMIN_CONF_FOR_API}"
  echo "export BACKEND_SECRET_KEY=$(seed_account admin secret_key)" >> "${CLIENT_ADMIN_CONF_FOR_API}"
  echo "export BACKEND_ENDPOINT_TYPE=api" >> "${CLIENT_ADMIN_CONF_FOR_API}"
  chmod +x "${CLIENT_ADMIN_CONF_FOR_API}"
  echo "# Indirectly access to the manager via the web server using a cookie-based login session (admin)" > "${CLIENT_ADMIN_CONF_FOR_SESSION}"
  echo "export BACKEND_ENDPOINT=http://127.0.0.1:${WEBSERVER_PORT}" >> "${CLIENT_ADMIN_CONF_FOR_SESSION}"

  case $(basename $SHELL) in
    fish)
        echo "set -e BACKEND_ACCESS_KEY" >> "${CLIENT_ADMIN_CONF_FOR_SESSION}"
        echo "set -e BACKEND_SECRET_KEY" >> "${CLIENT_ADMIN_CONF_FOR_SESSION}"
    ;;
    *)
        echo "unset BACKEND_ACCESS_KEY" >> "${CLIENT_ADMIN_CONF_FOR_SESSION}"
        echo "unset BACKEND_SECRET_KEY" >> "${CLIENT_ADMIN_CONF_FOR_SESSION}"
    ;;
  esac

  echo "export BACKEND_ENDPOINT_TYPE=session" >> "${CLIENT_ADMIN_CONF_FOR_SESSION}"
  echo "echo 'Run backend.ai login to make an active session.'" >> "${CLIENT_ADMIN_CONF_FOR_SESSION}"
  echo "echo 'Username: $(seed_account admin email)'" >> "${CLIENT_ADMIN_CONF_FOR_SESSION}"
  echo "echo 'Password: $(seed_account admin password)'" >> "${CLIENT_ADMIN_CONF_FOR_SESSION}"
  chmod +x "${CLIENT_ADMIN_CONF_FOR_SESSION}"
  CLIENT_DOMAINADMIN_CONF_FOR_API="env-local-domainadmin-api.sh"
  CLIENT_DOMAINADMIN_CONF_FOR_SESSION="env-local-domainadmin-session.sh"
  echo "# Directly access to the manager using API keypair (admin)" > "${CLIENT_DOMAINADMIN_CONF_FOR_API}"
  echo "export BACKEND_ENDPOINT=http://127.0.0.1:${MANAGER_PORT}/" >> "${CLIENT_DOMAINADMIN_CONF_FOR_API}"
  echo "export BACKEND_ACCESS_KEY=$(seed_account domain-admin access_key)" >> "${CLIENT_DOMAINADMIN_CONF_FOR_API}"
  echo "export BACKEND_SECRET_KEY=$(seed_account domain-admin secret_key)" >> "${CLIENT_DOMAINADMIN_CONF_FOR_API}"
  echo "export BACKEND_ENDPOINT_TYPE=api" >> "${CLIENT_DOMAINADMIN_CONF_FOR_API}"
  chmod +x "${CLIENT_DOMAINADMIN_CONF_FOR_API}"
  echo "# Indirectly access to the manager via the web server using a cookie-based login session (admin)" > "${CLIENT_DOMAINADMIN_CONF_FOR_SESSION}"
  echo "export BACKEND_ENDPOINT=http://127.0.0.1:${WEBSERVER_PORT}" >> "${CLIENT_DOMAINADMIN_CONF_FOR_SESSION}"

  case $(basename $SHELL) in
    fish)
        echo "set -e BACKEND_ACCESS_KEY" >> "${CLIENT_DOMAINADMIN_CONF_FOR_SESSION}"
        echo "set -e BACKEND_SECRET_KEY" >> "${CLIENT_DOMAINADMIN_CONF_FOR_SESSION}"
    ;;
    *)
        echo "unset BACKEND_ACCESS_KEY" >> "${CLIENT_DOMAINADMIN_CONF_FOR_SESSION}"
        echo "unset BACKEND_SECRET_KEY" >> "${CLIENT_DOMAINADMIN_CONF_FOR_SESSION}"
    ;;
  esac

  echo "export BACKEND_ENDPOINT_TYPE=session" >> "${CLIENT_DOMAINADMIN_CONF_FOR_SESSION}"
  echo "echo 'Run backend.ai login to make an active session.'" >> "${CLIENT_DOMAINADMIN_CONF_FOR_SESSION}"
  echo "echo 'Username: $(seed_account domain-admin email)'" >> "${CLIENT_DOMAINADMIN_CONF_FOR_SESSION}"
  echo "echo 'Password: $(seed_account domain-admin password)'" >> "${CLIENT_DOMAINADMIN_CONF_FOR_SESSION}"
  chmod +x "${CLIENT_DOMAINADMIN_CONF_FOR_SESSION}"
  CLIENT_USER_CONF_FOR_API="env-local-user-api.sh"
  CLIENT_USER_CONF_FOR_SESSION="env-local-user-session.sh"
  echo "# Directly access to the manager using API keypair (user)" > "${CLIENT_USER_CONF_FOR_API}"
  echo "export BACKEND_ENDPOINT=http://127.0.0.1:${MANAGER_PORT}/" >> "${CLIENT_USER_CONF_FOR_API}"
  echo "export BACKEND_ACCESS_KEY=$(seed_account user access_key)" >> "${CLIENT_USER_CONF_FOR_API}"
  echo "export BACKEND_SECRET_KEY=$(seed_account user secret_key)" >> "${CLIENT_USER_CONF_FOR_API}"
  echo "export BACKEND_ENDPOINT_TYPE=api" >> "${CLIENT_USER_CONF_FOR_API}"
  chmod +x "${CLIENT_USER_CONF_FOR_API}"
  CLIENT_USER2_CONF_FOR_API="env-local-user2-api.sh"
  CLIENT_USER2_CONF_FOR_SESSION="env-local-user2-session.sh"
  echo "# Directly access to the manager using API keypair (user2)" > "${CLIENT_USER2_CONF_FOR_API}"
  echo "export BACKEND_ENDPOINT=http://127.0.0.1:${MANAGER_PORT}/" >> "${CLIENT_USER2_CONF_FOR_API}"
  echo "export BACKEND_ACCESS_KEY=$(seed_account user2 access_key)" >> "${CLIENT_USER2_CONF_FOR_API}"
  echo "export BACKEND_SECRET_KEY=$(seed_account user2 secret_key)" >> "${CLIENT_USER2_CONF_FOR_API}"
  echo "export BACKEND_ENDPOINT_TYPE=api" >> "${CLIENT_USER2_CONF_FOR_API}"
  chmod +x "${CLIENT_USER2_CONF_FOR_API}"
  echo "# Indirectly access to the manager via the web server using a cookie-based login session (user)" > "${CLIENT_USER_CONF_FOR_SESSION}"
  echo "export BACKEND_ENDPOINT=http://127.0.0.1:${WEBSERVER_PORT}" >> "${CLIENT_USER_CONF_FOR_SESSION}"

  case $(basename $SHELL) in
    fish)
        echo "set -e BACKEND_ACCESS_KEY" >> "${CLIENT_USER_CONF_FOR_SESSION}"
        echo "set -e BACKEND_SECRET_KEY" >> "${CLIENT_USER_CONF_FOR_SESSION}"
    ;;
    *)
        echo "unset BACKEND_ACCESS_KEY" >> "${CLIENT_USER_CONF_FOR_SESSION}"
        echo "unset BACKEND_SECRET_KEY" >> "${CLIENT_USER_CONF_FOR_SESSION}"
    ;;
  esac

  echo "export BACKEND_ENDPOINT_TYPE=session" >> "${CLIENT_USER_CONF_FOR_SESSION}"
  echo "echo 'Run backend.ai login to make an active session.'" >> "${CLIENT_USER_CONF_FOR_SESSION}"
  echo "echo 'Username: $(seed_account user email)'" >> "${CLIENT_USER_CONF_FOR_SESSION}"
  echo "echo 'Password: $(seed_account user password)'" >> "${CLIENT_USER_CONF_FOR_SESSION}"
  chmod +x "${CLIENT_USER_CONF_FOR_SESSION}"

  show_info "Dumping the installed etcd configuration to ./dev.etcd.installed.json as a backup."
  ./backend.ai mgr etcd get --prefix '' > ./dev.etcd.installed.json

  show_info "Installation finished."
  echo "${GREEN}Development environment is now ready.${NC}"
  if [ $RANDOMIZE_CREDENTIALS -eq 1 ]; then
    show_important_note "Random credentials were generated. They are stored in the generated *.toml and env-local-*.sh files and in ${RPC_KEY_PATH}/."
    if [ $ENABLE_OBSERVABILITY -eq 1 ]; then
      echo "  Grafana admin password: ${GRAFANA_PASSWORD}"
    fi
    if [ $ENABLE_STORAGE -eq 1 ]; then
      echo "  MinIO root user/password: ${MINIO_ROOT_USER} / ${MINIO_ROOT_PASSWORD}"
    fi
  fi

  # TODO: Automate the following steps
  if [ $CONFIGURE_HA -eq 1 ]; then
    echo "${RED}[NOTE] Please add the following lines to \"/etc/hosts\" file in your host OS.${NC}"
    echo "${RED}127.0.0.1 node01${NC}"
    echo "${RED}127.0.0.1 node02${NC}"
    echo "${RED}127.0.0.1 node03${NC}"
  fi
}

if [ $CODESPACES != "true" ] || [ $CODESPACES_ON_CREATE -eq 1 ]; then
  setup_environment
fi
if [ $CODESPACES != "true" ] || [ $CODESPACES_POST_CREATE -eq 1 ]; then
  configure_backendai
  show_guide
fi
# vim: tw=0 sts=2 sw=2 et
