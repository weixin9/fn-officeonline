from pathlib import Path

ROOT = Path(__file__).resolve().parents[1] / "fpk" / "cmd"
ROOT.mkdir(parents=True, exist_ok=True)

MAIN = r'''#!/bin/bash
set -u

APP_NAME="officeonline"
APP_DEST="${TRIM_APPDEST:-/var/apps/${APP_NAME}/target}"
PKG_VAR="${TRIM_PKGVAR:-/var/apps/${APP_NAME}/var}"
PKG_ETC="${TRIM_PKGETC:-/var/apps/${APP_NAME}/etc}"
LOG_FILE="${PKG_VAR}/info.log"
PID_FILE="${PKG_VAR}/app.pid"
SOCK_FILE="${APP_DEST}/app.sock"

mkdir -p "${PKG_VAR}" "${PKG_ETC}"

log_msg() {
    echo "$(date '+%Y-%m-%d %H:%M:%S') - $1" >> "${LOG_FILE}" 2>&1
}

fail_msg() {
    log_msg "[ERROR] $1"
    if [ -n "${TRIM_TEMP_LOGFILE:-}" ]; then
        echo "$1" > "${TRIM_TEMP_LOGFILE}"
    fi
}

resolve_bin() {
    local arch
    arch="$(uname -m)"
    case "${arch}" in
        x86_64|amd64) echo "${APP_DEST}/bin/officeonline-linux-amd64" ;;
        aarch64|arm64) echo "${APP_DEST}/bin/officeonline-linux-arm64" ;;
        *) echo "${APP_DEST}/bin/officeonline-linux-amd64" ;;
    esac
}

check_process() {
    local pid="$1"
    [ -n "${pid}" ] && kill -0 "${pid}" 2>/dev/null
}

status() {
    if [ -f "${PID_FILE}" ]; then
        local pid
        pid=$(head -n 1 "${PID_FILE}" | tr -d '[:space:]')
        if check_process "${pid}"; then
            return 0
        fi
        rm -f "${PID_FILE}"
    fi
    return 1
}

start_process() {
    if status; then
        return 0
    fi
    local bin
    bin="$(resolve_bin)"
    chmod +x "${APP_DEST}/bin/"* 2>/dev/null || true
    if [ ! -f "${bin}" ]; then
        fail_msg "找不到应用主程序: ${bin}"
        return 1
    fi
    rm -f "${SOCK_FILE}"
    export TRIM_APPDEST="${APP_DEST}"
    export TRIM_PKGVAR="${PKG_VAR}"
    export TRIM_PKGETC="${PKG_ETC}"
    log_msg "Starting ${APP_NAME} with ${bin}"
    nohup "${bin}" >> "${LOG_FILE}" 2>&1 < /dev/null &
    local pid=$!
    printf "%s" "${pid}" > "${PID_FILE}"
    local i=0
    while [ $i -lt 40 ]; do
        if [ -S "${SOCK_FILE}" ]; then
            chmod 666 "${SOCK_FILE}" 2>/dev/null || true
            log_msg "Started pid=${pid}"
            return 0
        fi
        if ! check_process "${pid}"; then
            rm -f "${PID_FILE}"
            fail_msg "应用启动后立即退出，请查看日志"
            return 1
        fi
        sleep 0.25
        i=$((i + 1))
    done
    if check_process "${pid}"; then
        return 0
    fi
    fail_msg "应用启动超时"
    return 1
}

stop_process() {
    if [ -f "${PID_FILE}" ]; then
        local pid
        pid=$(head -n 1 "${PID_FILE}" | tr -d '[:space:]')
        if check_process "${pid}"; then
            kill -TERM "${pid}" 2>/dev/null || true
            local count=0
            while check_process "${pid}" && [ $count -lt 10 ]; do
                sleep 1
                count=$((count + 1))
            done
            if check_process "${pid}"; then
                kill -KILL "${pid}" 2>/dev/null || true
            fi
        fi
        rm -f "${PID_FILE}"
    fi
    rm -f "${SOCK_FILE}"
    return 0
}

case "${1:-}" in
    start) start_process; exit $? ;;
    stop) stop_process; exit 0 ;;
    status) if status; then exit 0; else exit 3; fi ;;
    *) echo "Usage: $0 {start|stop|status}" > "${TRIM_TEMP_LOGFILE:-/dev/null}"; exit 1 ;;
esac
'''

WRITE_SETTINGS = r'''#!/bin/bash
set -u
PKG_ETC="${TRIM_PKGETC:-/var/apps/officeonline/etc}"
PKG_VAR="${TRIM_PKGVAR:-/var/apps/officeonline/var}"
mkdir -p "${PKG_ETC}" "${PKG_VAR}"

PORT="${wizard_port:-18081}"
MODE="${wizard_mode:-direct}"
PUBLIC_URL="${wizard_public_base_url:-}"
RELAY_URL="${wizard_relay_url:-https://msoffice.hwxbox.cn}"
RELAY_TOKEN="${wizard_relay_token:-}"
DEFAULT_RELAY_TOKEN="11a462afb2281b4e9b77c3fe700876efe94066d0fc407f3a"
SETTINGS="${PKG_ETC}/settings.json"
DEVICE_ID=""
EXISTING_TOKEN=""
EXISTING_IPV6=""
if [ -f "${SETTINGS}" ]; then
    DEVICE_ID=$(grep -o '"deviceId": *"[^"]*"' "${SETTINGS}" | head -n 1 | sed 's/.*"\([^"]*\)"$/\1/')
    EXISTING_IPV6=$(grep -o '"listenIPv6": *[a-z]*' "${SETTINGS}" | head -n 1 | sed 's/.*: *//')
    EXISTING_TOKEN=$(grep -o '"relayToken": *"[^"]*"' "${SETTINGS}" | head -n 1 | sed 's/.*"\([^"]*\)"$/\1/')
fi
if [ -z "${DEVICE_ID}" ]; then
    DEVICE_ID=$(head -c 8 /dev/urandom | od -An -tx1 | tr -d ' \n')
fi

case "${PORT}" in
    ''|*[!0-9]*)
        echo "下载端口必须是数字" > "${TRIM_TEMP_LOGFILE:-/dev/stderr}"
        exit 1
        ;;
esac
if [ "${MODE}" != "relay" ]; then
    MODE="direct"
fi
if [ -z "${RELAY_URL}" ]; then
    RELAY_URL="https://msoffice.hwxbox.cn"
fi
if [ -z "${RELAY_TOKEN}" ]; then
    if [ -n "${EXISTING_TOKEN}" ]; then
        RELAY_TOKEN="${EXISTING_TOKEN}"
    else
        RELAY_TOKEN="${DEFAULT_RELAY_TOKEN}"
    fi
fi

case "${wizard_listen_ipv6:-}" in
    1|true|yes|on) LISTEN_IPV6=true ;;
    0|false|no|off) LISTEN_IPV6=false ;;
    *) if [ "${EXISTING_IPV6}" = "true" ]; then LISTEN_IPV6=true; else LISTEN_IPV6=false; fi ;;
esac

json_escape() {
    printf '%s' "$1" | sed 's/\\/\\\\/g; s/"/\\"/g'
}

cat > "${SETTINGS}" <<EOF
{
  "mode": "$(json_escape "${MODE}")",
  "publicBaseUrl": "$(json_escape "${PUBLIC_URL}")",
  "downloadPort": ${PORT},
  "listenIPv6": ${LISTEN_IPV6},
  "relayUrl": "$(json_escape "${RELAY_URL}")",
  "relayToken": "$(json_escape "${RELAY_TOKEN}")",
  "deviceId": "$(json_escape "${DEVICE_ID}")"
}
EOF
chmod 666 "${SETTINGS}" 2>/dev/null || true
'''

SCRIPTS = {
    "main": MAIN,
    "install_init": "#!/bin/bash\nexit 0\n",
    "upgrade_init": "#!/bin/bash\nexit 0\n",
    "uninstall_init": "#!/bin/bash\nexit 0\n",
    "config_init": "#!/bin/bash\nexit 0\n",
    "upgrade_callback": "#!/bin/bash\nexit 0\n",
    "uninstall_callback": "#!/bin/bash\nAPP_DEST=\"${TRIM_APPDEST:-/var/apps/officeonline/target}\"\nrm -f \"${APP_DEST}/app.sock\"\nexit 0\n",
    "install_callback": WRITE_SETTINGS + "exit 0\n",
    "config_callback": WRITE_SETTINGS + "exit 0\n",
}

for name, content in SCRIPTS.items():
    text = content.replace("\r\n", "\n")
    if not text.endswith("\n"):
        text += "\n"
    (ROOT / name).write_bytes(text.encode("utf-8"))

print(f"wrote {len(SCRIPTS)} scripts to {ROOT}")
