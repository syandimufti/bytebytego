# Deploying to a VPS (systemd + Caddy)

How to run both services on a single VPS behind Caddy with automatic HTTPS.
Assumes Ubuntu 22.04/24.04 on the VPS; adapt the package steps for other
distros.

## 1. Overview

Binaries are cross-compiled on your machine and copied up — the VPS never
needs a Go toolchain. Each service runs as a hardened systemd unit bound to
loopback; Caddy terminates TLS and proxies two subdomains to them.

```
                         your machine
                   make deploy (build + scp + ssh)
                              │
                              ▼
   browser ──HTTPS──▶  Caddy :443 / :80  ── VPS
                        │            │
     proximity.example.com    friends.example.com
                        │            │
                        ▼            ▼
              127.0.0.1:8081   127.0.0.1:8082
                 proximity      nearbyfriends
                 (systemd)        (systemd)
```

Artifacts in `deploy/`:

| File | Purpose |
|---|---|
| `deploy.sh` | The deploy script (`make deploy` runs it). Idempotent — first deploy and redeploy are the same path. |
| `config.env.example` | Template for your VPS host, domains, and email. Copy to `config.env` (gitignored). |
| `Caddyfile` | Reverse-proxy config with `__PLACEHOLDER__` domains; the script renders real values before upload. |
| `systemd/*.service` | One unit per service, installed to `/etc/systemd/system/`. |

## 2. Prerequisites

- A VPS you can ssh into as root (or a user with passwordless sudo).
- A domain you control, with access to its DNS records.
- Locally: Go 1.22+, `make`, `ssh`/`scp`.

## 3. VPS one-time setup

Update packages and open the firewall — 22 for ssh, 80/443 for Caddy
(80 must stay open: Let's Encrypt's HTTP challenge and the HTTPS redirect
both use it):

```sh
apt update && apt upgrade -y
ufw allow OpenSSH
ufw allow 80,443/tcp
ufw enable
```

Install Caddy from its official apt repo
([docs](https://caddyserver.com/docs/install#debian-ubuntu-raspbian)):

```sh
apt install -y debian-keyring debian-archive-keyring apt-transport-https curl
curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/gpg.key' \
  | gpg --dearmor -o /usr/share/keyrings/caddy-stable-archive-keyring.gpg
curl -1sLf 'https://dl.cloudsmith.io/public/caddy/stable/debian.deb.txt' \
  | tee /etc/apt/sources.list.d/caddy-stable.list
apt update && apt install -y caddy
```

The services themselves need nothing pre-installed — they're static binaries.

## 4. DNS

Create two A records (add AAAA too if your VPS has IPv6) pointing at the VPS
IP, e.g.:

```
proximity.example.com  A  203.0.113.10
friends.example.com    A  203.0.113.10
```

Verify propagation before the first deploy:

```sh
dig +short proximity.example.com
dig +short friends.example.com
```

Don't deploy until both return the VPS IP — if Caddy starts while DNS still
points elsewhere, Let's Encrypt issuance fails. Caddy retries automatically,
but repeated failures hit Let's Encrypt rate limits.

## 5. Local config

```sh
cp deploy/config.env.example deploy/config.env
```

Edit `deploy/config.env`: your VPS IP/hostname, ssh user, the two domains,
and an email for certificate expiry notices. Set `DEPLOY_GOARCH` from the
VPS's `uname -m` — `x86_64` → `amd64`, `aarch64` → `arm64`. The file is
gitignored, so your host and domains never end up in a commit.

## 6. First deploy

```sh
make deploy
```

The script:

1. Cross-compiles both services (`make build-linux`) into
   `bin/linux_<arch>/` — static binaries, `CGO_ENABLED=0`.
2. Renders `deploy/Caddyfile`, substituting your domains and email.
3. Copies binaries, unit files, and the rendered Caddyfile to a temp dir on
   the VPS.
4. Installs binaries into `/opt/bytebytego/bin/` (written to a `.new` name
   then `mv`'d over the old one, so a running binary is never truncated),
   installs the units, `daemon-reload`s, enables and restarts both services.
5. Installs `/etc/caddy/Caddyfile`, validates it, and reloads Caddy if it's
   running (a reload, not a restart — existing connections survive) or
   starts it if it isn't.
6. Smoke-checks `GET /health` on both loopback ports and confirms all three
   units are active.

On the first run Caddy also obtains the two certificates; that adds a few
seconds before the public URLs serve HTTPS.

## 7. Verify

On the VPS:

```sh
systemctl status proximity nearbyfriends
curl -s http://127.0.0.1:8081/health   # {"status":"ok"}
curl -s http://127.0.0.1:8082/health
```

From your machine:

```sh
curl -s https://proximity.example.com/health
curl -s https://friends.example.com/health
```

Open both UIs in a browser — `https://proximity.example.com` (business map,
radius search) and `https://friends.example.com` (friend map, draggable pin).

End-to-end SSE check — subscribe as Andi (user 1), then report a location
for his friend Budi (user 2) from a second terminal and watch the event
arrive on the open stream:

```sh
# terminal 1: hold the stream open
curl -N https://friends.example.com/v1/users/1/stream

# terminal 2: Budi reports a location
curl -X PUT https://friends.example.com/v1/users/2/location \
  -H 'Content-Type: application/json' \
  -d '{"latitude": -6.17, "longitude": 106.83}'
```

Terminal 1 should print a `location` event within a second. That proves the
whole path: TLS at Caddy, unbuffered proxying of the stream, and
fanout-on-write inside the service.

## 8. Redeploying

Edit code, then:

```sh
make deploy
```

Each service is down for roughly a second while systemd restarts it. Browser
SSE clients reconnect automatically (`EventSource` retries and the UI
re-fetches its snapshot on `onopen`). All state is in-memory, so presence
and any moved pins reset to the seed data on every restart — see §10.

## 9. Troubleshooting

Logs go to journald:

```sh
journalctl -u proximity -f
journalctl -u nearbyfriends -f
journalctl -u caddy -f
```

| Symptom | Likely cause |
|---|---|
| Browser shows a TLS error; `journalctl -u caddy` logs ACME failures | DNS hasn't propagated to the VPS IP yet, or port 80 is blocked (check `ufw status`). |
| Unit fails with `bind: address already in use` | The `-addr` flag was removed from a unit file (both services default to `:8080`, colliding), or another process holds the port — `ss -ltnp \| grep 808`. |
| Deploy fails with `caddy.service is not active, cannot reload` | Caddy is installed but stopped. The script now starts it automatically; on older script versions run `systemctl enable --now caddy` on the VPS. Find out why it was down with `journalctl -u caddy -n 50`. |
| Caddy returns 502 | The backing service is down — `systemctl status` it and read its journal. |
| SSE stream connects but events never arrive | A proxy in front is buffering. With the shipped Caddyfile this shouldn't happen (`flush_interval -1`); check any CDN/LB you've added in front of Caddy. |
| Service exits killed by a signal with nothing in its log | A systemd hardening directive is blocking something a code change now needs. Comment out the lines under "extra hardening" in the unit file one at a time to isolate. |

## 10. Notes and limitations

- **State is in-memory by design.** Every restart reseeds the 100 Jakarta
  businesses and the 6-user friendship graph. This repo teaches the book's
  designs, not persistence — don't bolt a database on here.
- One instance per service; no sticky routing or horizontal scale. The
  chapter tutorials cover what the production architectures add.
- Deploys push from your laptop; there's no CI. `make deploy` is the whole
  pipeline.
