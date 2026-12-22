# Deployment & secrets

How the server takes its configuration, and where secrets belong so they
stay out of `argv` (visible in `systemctl status` / `ps` / `/proc`) and shell
history.

## Two mechanisms, by run context

| Context | Mechanism | Why |
| --- | --- | --- |
| **systemd service** (production) | `EnvironmentFile=` with an **absolute** path, file owned `root:root`, mode `0600` | systemd's CWD is `WorkingDirectory=` or, if unset, `/` — so a CWD-relative `.env` is unreliable here. `EnvironmentFile` is CWD-independent and auditable. |
| **interactive / dev** (`go run`) | a private `.env` file that you load first: `set -a; . ./.env; set +a` | Keeps secrets out of shell history. The server does not read `.env` itself. The file is in `.gitignore`. |

> Precedence: explicit **flag** (where one exists) > **env var** >
> built-in default. Put secrets in the env var, not the flag.

---

## Backend — `horstreporter` (systemd)

Reads these from the environment (flags still win when passed):

| Env var | Flag equivalent | Notes |
| --- | --- | --- |
| `DX_POSTGRES_DSN` | `-dx-postgres-dsn` | Postgres DSN incl. password. Logged **masked** (`maskDSN`), with a `DSN source:` provenance line. |
| `RBN_CALLSIGN` | `-rbn-callsign` | Callsign sent to the RBN relay. Legacy fallback: `DXCLUSTER_USERNAME` (the removed DX cluster ingest's login) is still read when this is unset. |
| `QRZ_USERNAME` / `QRZ_PASSWORD` | `-qrz-username` / `-qrz-password` | QRZ.com XML login (needs an XML subscription for the grid field). Used with `-rbn-enable` to look up the locators of RBN stations that no PSKReporter / WSPR report showed. Optional: without it, RBN uses the skimmer list and the PSKReporter / WSPR callsign cache only. Answers are kept in the `callsign_locators` table. |

`/etc/default/horstreporter` (`root:root`, `0600`) holds both: the secrets as
env vars and the non-secret flags in `ARGS`:

```
# horstreporter args (non-secret) + secrets as env vars; mode 0600
DX_POSTGRES_DSN=postgres://dxuser:CHANGEME@localhost:5432/dxdata?sslmode=disable
RBN_CALLSIGN=YOURCALL
QRZ_USERNAME=YOURCALL
QRZ_PASSWORD=…
ARGS="-port 443 -domain horstreporter.kgbvax.net -pprof -compress -max-clients 150 \
  -log-file /home/hk/horst.log -log-level=INFO …"
```

Unit `[Service]` section (`/etc/systemd/system/horstreporter.service`):

```ini
[Service]
User=hk
Group=hk
WorkingDirectory=/opt/horstreporter
EnvironmentFile=-/etc/default/horstreporter
ExecStart=/opt/horstreporter/horstreporter-linux-x64 $ARGS
```

`deploy.sh` builds the binary, uploads it, and runs `scripts/deploy-remote.sh` on
the server. That script installs the binary while the old version runs, restarts
the service, and waits until `/api/stats` answers. If the new version crashes or
does not answer, the script restores the previous version and `deploy.sh` exits
with an error. The previous binary stays at
`/opt/horstreporter/horstreporter-linux-x64.prev`. To use another address for the
health test, set `HEALTH_URL`.

`deploy.sh` does **not** touch the unit. In the env file, it only removes flags
that no longer exist, and it keeps a `.bak` copy. Make all other edits on the
host, then run `systemctl daemon-reload && systemctl restart horstreporter`. Keep
a `.bak` of the unit and the env file, and make sure that `systemctl is-active`
reports `active`.

---

## Rotation

Moving a secret to an `EnvironmentFile` stops *future* `argv` exposure but does
not undo past exposure (old `systemctl status` output, logs, shell history). If a
secret was ever printed, **rotate it**: change it at the source (Postgres role), update the env file, and restart the service.
