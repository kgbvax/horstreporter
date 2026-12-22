#!/bin/bash
# Runs on the server: deploy.sh sends it over SSH after the upload.
# Installs the new binary, restarts the service, and makes sure that it answers.
# If it does not, the previous binary and environment file come back.
#
# Usage: deploy-remote.sh <uploaded binary> <health URL>
set -euo pipefail

UPLOAD="$1"
HEALTH_URL="$2"

SERVICE=horstreporter
BIN="${HORST_BIN:-/opt/horstreporter/horstreporter-linux-x64}"
ENVFILE="${HORST_ENVFILE:-/etc/default/horstreporter}"
# The first start of a release can run migrations before it listens.
HEALTH_TIMEOUT="${HORST_HEALTH_TIMEOUT:-180}"
# How long the service must stay up after its first good answer.
SETTLE="${HORST_SETTLE:-10}"

# If the SSH connection drops, finish the deploy or the rollback.
trap '' HUP PIPE
say() { echo "$@" 2>/dev/null || true; }

service_pid() { systemctl show "$SERVICE" -p MainPID --value; }
answers() { curl -fsSk --max-time 5 -o /dev/null "${CURL_RESOLVE[@]}" "$HEALTH_URL" 2>/dev/null; }

# Healthy: the process that the restart created answers, and still runs after
# the settle time. A crash loop shows up as a changed or missing PID.
healthy() {
    local pid deadline
    pid=$(service_pid)
    [ "${pid:-0}" != 0 ] || return 1
    deadline=$((SECONDS + HEALTH_TIMEOUT))
    until answers; do
        [ "$(service_pid)" = "$pid" ] || return 1
        [ "$SECONDS" -lt "$deadline" ] || return 1
        sleep 1
    done
    sleep "$SETTLE"
    [ "$(service_pid)" = "$pid" ] && answers
}

restart_and_verify() {
    sudo systemctl restart "$SERVICE" && healthy
}

# Flags that no longer exist: Go's flag parser exits on unknown flags and
# would crash-loop the service. Strip them from ARGS in the EnvironmentFile
# (idempotent; keeps a .bak of the file when something changed).
# REMOVED_FLAGS take a value ("-f v" or "-f=v"): the next token goes too.
# REMOVED_BOOL_FLAGS are booleans ("-f" or "-f=true"): never swallow the
# next token, which is the following flag.
REMOVED_FLAGS="horstprop-url opmode-agent-url pathscope-url proplab-cell-retention-days dxcluster-endpoint dxcluster-reconnect-seconds dxcluster-username dxcluster-password push-vapid-subscriber push-vapid-private-key push-vapid-public-key"
REMOVED_BOOL_FLAGS="proplab-sw-enable dxcluster-enable dxcluster-verbose push-enable"
ENV_CHANGED=0
backup_env_once() {
    if [ "$ENV_CHANGED" = 0 ]; then
        sudo cp -p "$ENVFILE" "${ENVFILE}.bak"
        ENV_CHANGED=1
    fi
}
strip_removed_flags() {
    local f
    sudo test -f "$ENVFILE" || return 0
    for f in $REMOVED_FLAGS; do
        if sudo grep -Eq -- "-{1,2}${f}([= ][^ \"']*)?" "$ENVFILE"; then
            say "Removing obsolete flag -${f} from ${ENVFILE}"
            backup_env_once
            sudo sed -E -i "s/ ?-{1,2}${f}([= ][^ \"']*)?//g" "$ENVFILE"
        fi
    done
    for f in $REMOVED_BOOL_FLAGS; do
        if sudo grep -Eq -- "-{1,2}${f}(=[^ \"']*)?( |\"|$)" "$ENVFILE"; then
            say "Removing obsolete flag -${f} from ${ENVFILE}"
            backup_env_once
            sudo sed -E -i "s/ ?-{1,2}${f}(=[^ \"']*)?( |\"|$)/\2/g" "$ENVFILE"
        fi
    done
}

rollback() {
    say "The new version is not healthy. Recent log:"
    sudo journalctl -u "$SERVICE" -n 30 --no-pager 2>/dev/null || true
    if [ "$HAVE_PREV" = 0 ]; then
        say "ERROR: there is no previous version to go back to."
        exit 1
    fi
    say "Rolling back to the previous version..."
    sudo cp -p "${BIN}.prev" "${BIN}.new"
    sudo mv -f "${BIN}.new" "$BIN"
    [ "$ENV_CHANGED" = 0 ] || sudo cp -p "${ENVFILE}.bak" "$ENVFILE"
    if restart_and_verify; then
        say "ERROR: deploy failed. The previous version runs again."
    else
        say "ERROR: deploy failed, and the previous version is not healthy either. Look at the service now."
    fi
    exit 1
}

main() {
    local host port
    command -v curl >/dev/null || { say "ERROR: curl is missing on the server. Nothing was changed."; exit 1; }
    [ -s "$UPLOAD" ] || { say "ERROR: $UPLOAD is missing or empty. Nothing was changed."; exit 1; }

    # Ask this machine, whatever DNS says.
    host=${HEALTH_URL#*://}; host=${host%%/*}
    case "$HEALTH_URL" in https:*) port=443 ;; *) port=80 ;; esac
    case "$host" in *:*) port=${host##*:}; host=${host%%:*} ;; esac
    CURL_RESOLVE=(--resolve "${host}:${port}:127.0.0.1")

    answers || say "WARNING: the running service does not answer at $HEALTH_URL. If the new one does not either, this deploy rolls back."

    # Everything that can fail for lack of space or permission happens while
    # the old version still runs. The rename is atomic.
    HAVE_PREV=0
    if sudo test -f "$BIN"; then
        sudo cp -p "$BIN" "${BIN}.prev"
        HAVE_PREV=1
    fi
    sudo install -o hk -g hk -m 755 "$UPLOAD" "${BIN}.new"
    strip_removed_flags
    sudo mv -f "${BIN}.new" "$BIN"

    say "Restarting $SERVICE (waiting up to ${HEALTH_TIMEOUT}s for an answer)..."
    restart_and_verify || rollback
    rm -f "$UPLOAD" || true

    # horstvideo sidecar retired with the time-travel feature: tear it down.
    if systemctl list-unit-files horstvideo.service 2>/dev/null | grep -q '^horstvideo'; then
        sudo systemctl disable --now horstvideo || true
        sudo rm -f /etc/systemd/system/horstvideo.service /opt/horstreporter/horstvideo-linux-x64 || true
        sudo systemctl daemon-reload || true
    fi
    say "The new version is healthy. The previous binary is ${BIN}.prev."
}

# One call at the end: bash reads this script from the SSH connection, and must
# have all of it before it changes anything.
main; exit 0
