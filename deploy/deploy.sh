#!/usr/bin/env bash
# Deploy both services to a VPS: cross-compile, scp, install systemd units,
# restart, reload Caddy. Idempotent — first deploy and redeploy are the same
# path. One-time VPS setup (DNS, ufw, Caddy install) lives in docs/deploy.md.
set -euo pipefail

cd "$(dirname "$0")/.."

if [ ! -f deploy/config.env ]; then
	echo "deploy/config.env not found." >&2
	echo "Copy deploy/config.env.example to deploy/config.env and edit it." >&2
	exit 1
fi
# shellcheck source=config.env.example
source deploy/config.env

for var in DEPLOY_HOST DEPLOY_USER DEPLOY_GOARCH PROXIMITY_DOMAIN FRIENDS_DOMAIN CADDY_EMAIL; do
	if [ -z "${!var:-}" ]; then
		echo "deploy/config.env: $var is not set" >&2
		exit 1
	fi
done

SSH_TARGET="$DEPLOY_USER@$DEPLOY_HOST"
SUDO="sudo"
if [ "$DEPLOY_USER" = "root" ]; then
	SUDO=""
fi

echo "==> Building linux/$DEPLOY_GOARCH binaries"
make build-linux GOARCH="$DEPLOY_GOARCH"

echo "==> Rendering Caddyfile"
LOCAL_TMP=$(mktemp -d)
trap 'rm -rf "$LOCAL_TMP"' EXIT
sed \
	-e "s|__PROXIMITY_DOMAIN__|$PROXIMITY_DOMAIN|g" \
	-e "s|__FRIENDS_DOMAIN__|$FRIENDS_DOMAIN|g" \
	-e "s|__CADDY_EMAIL__|$CADDY_EMAIL|g" \
	deploy/Caddyfile >"$LOCAL_TMP/Caddyfile"

echo "==> Copying artifacts to $SSH_TARGET"
REMOTE_TMP=$(ssh "$SSH_TARGET" mktemp -d)
scp -q \
	"bin/linux_$DEPLOY_GOARCH/proximity" \
	"bin/linux_$DEPLOY_GOARCH/nearbyfriends" \
	deploy/systemd/proximity.service \
	deploy/systemd/nearbyfriends.service \
	"$LOCAL_TMP/Caddyfile" \
	"$SSH_TARGET:$REMOTE_TMP/"

echo "==> Installing and restarting on $SSH_TARGET"
# $SUDO and $REMOTE_TMP expand locally; nothing in the heredoc needs
# remote-side variables.
ssh "$SSH_TARGET" 'bash -s' <<EOF
set -euo pipefail

$SUDO install -d /opt/bytebytego/bin

# Replace binaries atomically: the running process keeps its old inode
# (no ETXTBSY); the restart below picks up the new file.
for svc in proximity nearbyfriends; do
	$SUDO install -m0755 "$REMOTE_TMP/\$svc" "/opt/bytebytego/bin/\$svc.new"
	$SUDO mv -f "/opt/bytebytego/bin/\$svc.new" "/opt/bytebytego/bin/\$svc"
done

$SUDO install -m0644 "$REMOTE_TMP/proximity.service" "$REMOTE_TMP/nearbyfriends.service" /etc/systemd/system/
$SUDO systemctl daemon-reload
$SUDO systemctl enable proximity nearbyfriends
$SUDO systemctl restart proximity nearbyfriends

if ! command -v caddy >/dev/null 2>&1; then
	echo "Caddy is not installed on the VPS — see docs/deploy.md step 3." >&2
	exit 1
fi
$SUDO install -m0644 "$REMOTE_TMP/Caddyfile" /etc/caddy/Caddyfile
$SUDO caddy validate --config /etc/caddy/Caddyfile
$SUDO systemctl enable caddy
$SUDO systemctl reload-or-restart caddy

rm -rf "$REMOTE_TMP"

# Smoke check: retry briefly — restart returns before the listener binds.
for port in 8081 8082; do
	ok=""
	for _ in 1 2 3 4 5; do
		if curl -fsS "http://127.0.0.1:\$port/health" >/dev/null 2>&1; then
			ok=yes
			break
		fi
		sleep 1
	done
	if [ -z "\$ok" ]; then
		echo "health check failed on 127.0.0.1:\$port" >&2
		exit 1
	fi
done
systemctl is-active proximity nearbyfriends caddy >/dev/null
EOF

echo "==> Deployed."
echo "    proximity:     https://$PROXIMITY_DOMAIN"
echo "    nearbyfriends: https://$FRIENDS_DOMAIN"
