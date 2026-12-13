# Local operator agent API (v1)

Status: the rig tune and composite Tune + Turn endpoints were removed on 2026-12-10. The browser never called them after the Chase Queue was removed. The agent now reads the live rig state from WaveLogGate and does not write to the radio.

The `horstoperator-agent` listens on `127.0.0.1:9955`. The browser calls it directly under `/v1/`.

The file name is historic. The DX cluster module that it first described no longer exists.

## Architecture recap

The system has three tiers. Operator secrets stay on the operator machine.

- **HorstReporter backend.** It is shared by all operators and holds no operator secrets. It serves raw spots (`/api/stream`), the per-band baseline (`/api/dx_conditions`), and the other endpoints in `docs/api.md`.
- **horstoperator-agent.** It runs on the operator machine and holds the rotor access. It reverse-proxies `/` to the backend, so the browser sees one origin. `/v1/*` stays local. Everything else goes to the backend.
- **Browser.** It calls the agent directly for rotor control and for the live rig readback.

The backend never proxies to the agent.

## Conventions

- All endpoints are local to the agent under `/v1/`.
- `permit_control` guards every write to hardware. It uses three levels (server, agent, user), the same as `/v1/antenna/rotate`.
- An error response has a non-2xx status and the body `{"ok":false,"error":"...","code":"..."}`. A permission error uses status `403`.

## Rig readback

If you start the agent with `-rig-transport waveloggate`, the agent opens a WebSocket to WaveLogGate. The WebSocket port is 54322 on the host of `-rig-waveloggate-url`. WaveLogGate sends the radio frequency and mode over this connection.

The agent puts the latest rig state in the `rig` block of `GET /v1/antenna/state`. The block has the fields `freq_hz`, `mode`, `split`, and `online`. It can also have `power`, `radio`, `freq_rx_hz`, and `mode_rx`. The agent leaves the block out when no rig readback is set or when no status has arrived yet. The browser shows the state in the status line, and Horst-Kevin uses it to find the current band.

The agent does not write to the radio. The old `-rig-transport log4om` value and the `-rig-log4om-addr` flag no longer exist. If you set `RIG_TRANSPORT=log4om`, the agent logs `unknown -rig-transport` and turns the rig readback off.

## Not implemented

The lazy QSO note (`GET /v1/qso?ref=...`) was a design idea for the Chase Queue. The agent does not implement it.

The idea of rig preview on VFO-B, split operation, and a `rigctld` or `FLRig` backend was also only a design. The agent has no code for it.

## Interaction summary

- The browser reads rotor and rig state from `GET /v1/antenna/state`.
- The browser sends rotor commands to `POST /v1/antenna/rotate`. It sends UltraBeam commands to `POST /v1/antenna/beam`.
