#!/bin/bash

# Exit on error
set -euo pipefail
cd "$(dirname "$0")"

HOST="horstreporter.kgbvax.net"
# Default to root, but allow overriding by passing a username as the first argument
USER=${1:-root}

# Build mode: static only
MODE=${2:-static}
BINARY_NAME="horstreporter-linux-x64"
if [ "$MODE" != "static" ]; then
    echo "Usage: $0 [user] [static]"
    exit 1
fi

echo "Building Linux x64 binary (mode=$MODE)..."
./build_linux_x64.sh "$MODE"

echo "Uploading $BINARY_NAME to ${USER}@${HOST}..."
scp "$BINARY_NAME" "${USER}@${HOST}:/tmp/"

# HEALTH_URL must be an address that the service itself answers on the server.
HEALTH_URL="${HEALTH_URL:-https://${HOST}/api/stats}"
echo "Installing and restarting service on ${HOST}..."
ssh "${USER}@${HOST}" bash -s -- "/tmp/$BINARY_NAME" "$HEALTH_URL" < scripts/deploy-remote.sh

echo "Deployment complete!"
