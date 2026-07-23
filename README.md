# Flaky Network UDP Transport

Implement a sender and receiver that carry 20 ms audio frames over a lossy UDP relay: recover enough packets to stay under 1% misses and 2× byte overhead, then play each frame to the harness player before `T0 + DELAY_MS + i×20ms`. The harness (`run.py`) supplies frames on `:47010`, scores playout on `:47020`, and models relay loss/jitter between your binaries.

```mermaid
flowchart LR
  Source["Harness source"] -->|47010| Sender
  Sender -->|47001| Relay
  Relay -->|47002| Receiver
  Receiver -->|47020| Player["Harness player"]
  Receiver -->|47003 NACK| Relay
  Relay -->|47004 reply| Sender
```

## File structure

```
plivo-systems-24112041/
├── cursorrules.md                 # Cursor agent conventions for this repo
├── udp_transport_build_*.plan.md  # build plan (dev notes)
├── docs/
│   ├── NOTES.md                   # design notes (deliverable)
│   ├── RUNLOG.md                  # measured experiment log (deliverable)
│   └── SUMMARY.html               # architecture summary (deliverable)
└── systems_handout/
    ├── cmd/sender/main.go         # sender: read harness, FEC parity, relay uplink, NACK replies
    ├── cmd/receiver/main.go       # receiver: jitter buffer, FEC/NACK recovery, scheduled playout
    ├── internal/protocol/protocol.go  # 9-byte header, packet types, port constants
    ├── internal/envcfg/envcfg.go  # T0, DURATION_S, DELAY_MS from harness env
    ├── go.mod                     # Go module (stdlib only)
    ├── Makefile                   # build sender + receiver
    ├── profiles/A.json            # profile A loss/jitter (provided harness)
    ├── profiles/B.json            # profile B loss/jitter (provided harness)
    ├── run.py                     # orchestrates relay + endpoints + scoring (provided harness)
    ├── common.py                  # shared ports/constants (provided harness, do not modify)
    ├── endpoints.py               # harness source/player (provided harness, do not modify)
    ├── relay.py                   # lossy UDP relay (provided harness, do not modify)
    ├── score.py                   # miss/overhead validity check (provided harness, do not modify)
    └── sender.c / receiver.c      # reference C stubs (provided harness, do not modify)
```

## Build & run

```bash
cd systems_handout
make
python3 run.py --profile profiles/A.json --delay_ms 83
python3 run.py --profile profiles/B.json --delay_ms 165
```

## Results

| Profile | delay_ms | miss% | overhead | Valid |
|---------|----------|-------|----------|-------|
| A       | 83       | 0.73  | 1.32×    | YES   |
| B       | 165      | 1.00  | 1.54×    | YES   |

Numbers from final validation in [RUNLOG.md](docs/RUNLOG.md). More detail: [NOTES.md](docs/NOTES.md), [SUMMARY.html](https://plivo-flakynet-summary-24112041.netlify.app/SUMMARY.html) (also in [docs/SUMMARY.html](docs/SUMMARY.html)).
