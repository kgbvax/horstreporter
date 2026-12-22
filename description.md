# HorstSuite

*A family of small, focused tools for HF amateur radio operators — real-time
propagation awareness and link scoring, built
to run on your own hardware.*

---

## What it is

HorstSuite helps you answer the questions
that matter at the rig, right now:

- **Where are my signals being heard, and which bands are open?**
- **Is this opening unusual, or just an ordinary day?**
- **Is this DX spot actually workable from my station?**
- **Is it a new one — a new entity, band, mode, state, or park?**

It is one self-contained program that you run yourself. There is no central
cloud service to sign up for, no telemetry, and no account. You point a tool at
your callsign or grid square and it starts working.

The suite is written in Go and ships as small single binaries with an embedded
web interface. A component runs comfortably on a Raspberry Pi, a home server, or
the shack PC, and you reach it from any browser on your network.

---

## Design principles

A few choices shape the whole suite:

- **Local-first.** The tools run on your hardware. Your station's log, your
  hunted-parks list, and your operating habits stay on your machine.
- **Small and composable.** The server is a single binary and exposes a plain HTTP
  interface that other tools can read.
- **Empirical before model.** Where the suite scores or judges conditions, it
  prefers real reception reports — what is actually being heard — over
  theoretical prediction, and is honest about confidence when data is thin.
- **No lock-in.** Plain web pages, standard protocols (MQTT, HTTP), and
  open formats. It sits alongside your existing logger and rotator software
  rather than replacing them.

---

## The components

### HorstReporter — live propagation viewer

The centrepiece. HorstReporter ingests live reception reports from the worldwide
**PSK Reporter** network (and, optionally, a DX cluster) and shows you current
propagation on an interactive world map.

- **Two map projections:** a classic **Mercator** world view for global context,
  and an **Azimuthal (polar)** view centred on your station for judging bearings
  at a glance.
- **Filtering that matches how you operate:** any of 14 bands from 160 m to 2 m,
  with High/Low/SSB presets; signal-strength thresholds for CW/digital or phone;
  and a rolling history window you set from 1 to 60 minutes.
- **Context overlays:** a live grey-line terminator, DXCC country colouring, and
  entity labels with an adjustable density.
- **Band stats panel:** per-band distance-vs-SNR scatter and reports-over-time
  charts, each compared against a historical baseline, plus a single
  good/fair/poor verdict (or "not enough data yet") with a confidence figure.
- **Hands-free scanning:** an optional band-cycle mode that rotates through your
  selected bands automatically.

*Benefit:* you can see, within seconds of opening a page, which paths are open
from your location — without transmitting and without guesswork.

### DXPulse — band × region matrix

A compact, non-geographic companion view inside HorstReporter. DXPulse lays out
**bands against world regions** in a coloured grid so you can scan the entire
spectrum in a glance.

- **Quality mode** answers *"what's open now?"* by absolute activity.
- **Anomaly mode** answers *"is today unusual?"* by comparing each band–region
  cell against its historical baseline (e.g. "×2.8 baseline" flags a genuine
  opening worth acting on).
- **Summary cards** highlight the best bands, top regions, and strongest
  band–region combinations.

*Benefit:* a fast triage view for spotting the openings that are actually out of
the ordinary, before you dig into the map.

## How the pieces fit together

```
   PSK Reporter (MQTT)
          │
          ▼
   ┌──────────────┐
   │ HorstReporter│
   │  + DXPulse   │
   │  (map + API) │
   └──────┬───────┘
          ▼
     your browser
```

HorstReporter runs on its own. DXPulse is a view inside it.

---

## At a glance

| Component | Role | Runs where | Needs |
| --- | --- | --- | --- |
| **HorstReporter** | Live propagation map + band stats | Pi / server / PC | Nothing (a callsign or grid) |
| **DXPulse** | Band × region opening matrix | with HorstReporter | — |

---

## Who it's for

- **The casual operator** who wants a propagation map open next to the logger and
  a nudge when a new region lights up on a band worth trying.
- **The DXer and contester** who wants to know whether an opening is genuinely
  unusual, whether a spot is workable from their QTH, and whether it's a new one
  — fast.
- **The station builder** who wants to measure the real reach of an antenna by
  watching how far reception reports extend, band by band.
- **The tinkerer** who prefers software that runs on their own Pi or server,
  reads plain formats, and keeps their data local.

---

## What it asks of you

- No account, and nothing to sign up for.
- A modern browser.
- A little willingness to run a small program. The binaries are self-contained.

---

## In short

HorstSuite is a connected set of small, honest tools for seeing HF propagation as
it happens, judging whether a path is worth your time, and knowing when you've
found a new one — all on hardware you control, with
your data staying where it belongs.

*HorstSuite is open-source software. Feedback, bug reports, and contributions are
welcome.*
