# RUNLOG — Flaky Network UDP Transport

Experiments logged per cursorrules: profile, delay_ms, miss %, overhead, change, rationale.
All runs use harness defaults unless noted (`--seed 1`, `--duration 30`, 1500 frames).

---

## Step 0 — Naive C baseline (reference)

**Harness notes (relay.py):**
- Two independent lanes: **up** (47001→47002, media) and **down** (47003→47004, feedback), each with its own seeded RNG (`seed` and `seed+1`).
- Per packet on receive: maybe **drop** (Bernoulli loss or Gilbert-Elliott burst), **delay** (uniform `[delay_min_ms, delay_max_ms]` + optional spike), maybe **dup** (second copy with independent delay → reorder).
- Bytes counted on relay **receive** per lane → `relay_stats.json` (`up_bytes`, `down_bytes`). Dropped packets still counted.
- Impairments depend on exact packet sequence sent; same seed ≠ same drops if protocol changes.

**Scoring notes (score.py):**
- Miss = frame absent at deadline OR SHA256 payload mismatch vs harness seed.
- Player (endpoints.py) credits **first** arrival before deadline `T0 + DELAY_MS + i*20ms` only.
- Overhead = `(up_bytes + down_bytes) / (n_frames × 160)`.
- **Valid** = miss ≤ 1% AND overhead ≤ 2.0×; lower `delay_ms` wins among valid runs.

---

### Run 0.1 — C baseline, profile A

| Field | Value |
|---|---|
| Profile | A_mild (2% loss, 10–40ms delay, 0.5% dup) |
| delay_ms | 40 |
| Miss rate | **6.73%** (101/1500) |
| Overhead | **1.02×** (up 246000 B, feedback 0 B) |
| Relay drops/dups | 34 dropped, 10 duplicated |
| Result | **INVALID** (miss > 1%) |
| Change | Naive C passthrough (`sender.c` / `receiver.c`) — no jitter buffer, no FEC, no NACK |
| Why | Establish reference: overhead is fine (~1×) but loss + relay delay causes late/missing playout |

Command:
```bash
python3 run.py --profile profiles/A.json --delay_ms 40 \
  --sender_cmd ./sender_c --receiver_cmd ./receiver_c
```

---

### Run 0.2 — C baseline, profile B

| Field | Value |
|---|---|
| Profile | B_moderate (5% loss, 20–80ms delay, 1% dup) |
| delay_ms | 40 |
| Miss rate | **71.27%** (1069/1500) |
| Overhead | **1.02×** (up 246000 B, feedback 0 B) |
| Relay drops/dups | 81 dropped, 17 duplicated |
| Result | **INVALID** (miss >> 1%) |
| Change | Same naive C passthrough |
| Why | Higher loss + longer relay delay (up to 80ms) vs 40ms playout budget → most frames arrive too late |

Command:
```bash
python3 run.py --profile profiles/B.json --delay_ms 40 \
  --sender_cmd ./sender_c --receiver_cmd ./receiver_c
```

---

## Baseline takeaways

1. **Bandwidth is not the problem** — passthrough uses ~1.02× (164 B/frame × 1500 = 246000 B raw uplink).
2. **Miss rate is the blocker** — no jitter buffer means playout deadline is effectively "arrival time"; relay delay alone can exceed `delay_ms`.
3. **Profile B is much harsher at low delay** — 40ms playout budget vs up to 80ms relay delay guarantees massive misses without buffering.
4. **Feedback path unused** — baseline sends 0 down_bytes; room in 2× budget for NACK/FEC later.
5. **Next step (0b):** Scaffold Go module with same passthrough behavior to confirm pipe before adding recovery mechanisms.

---

## Step 0b — Go scaffold (passthrough)

**Scaffold created:**
- `go.mod` — module `flakynet`, Go 1.21
- `Makefile` — `go build -o sender/receiver ./cmd/...`
- `internal/protocol/protocol.go` — ports, `PayloadBytes`, `FrameMS`, packet type constants
- `cmd/sender/main.go` — bind `:47010`, forward raw harness frames to `:47001` unchanged
- `cmd/receiver/main.go` — bind `:47002`, forward raw packets to `:47020` unchanged

Mirrors naive C baseline: no custom wire format, no jitter buffer, no FEC, no NACK.

---

### Run 0b.1 — Go passthrough, profile A (plan verification)

| Field | Value |
|---|---|
| Profile | A_mild |
| delay_ms | 200 |
| Miss rate | **2.27%** (34/1500) |
| Overhead | **1.02×** (up 246000 B, feedback 0 B) |
| Relay drops/dups | 34 dropped, 10 duplicated |
| Result | **INVALID** (miss = drop count; no recovery) |
| Change | Go passthrough scaffold |
| Why | Confirm end-to-end pipe: miss rate equals relay drops exactly; overhead matches C baseline |

Command:
```bash
go build -o sender.exe ./cmd/sender && go build -o receiver.exe ./cmd/receiver
python run.py --profile profiles/A.json --delay_ms 200 --sender_cmd ./sender.exe --receiver_cmd ./receiver.exe
```

---

### Run 0b.2 — Go passthrough, profile B

| Field | Value |
|---|---|
| Profile | B_moderate |
| delay_ms | 200 |
| Miss rate | **5.40%** (81/1500) |
| Overhead | **1.02×** (up 246000 B, feedback 0 B) |
| Relay drops/dups | 81 dropped, 17 duplicated |
| Result | **INVALID** (miss = drop count) |
| Change | Same Go passthrough |
| Why | Pipe works on harsher profile; misses track losses 1:1 |

---

### Run 0b.3 — Go passthrough, profile A at low delay (sanity vs C)

| Field | Value |
|---|---|
| Profile | A_mild |
| delay_ms | 40 |
| Miss rate | **32.67%** (490/1500) |
| Overhead | **1.02×** |
| Result | **INVALID** |
| Change | Same Go passthrough |
| Why | Confirms no jitter buffer — low delay causes many late arrivals (Worse on Windows than C/WSL at 40ms due to scheduling; recovery needed regardless) |

---

## Step 0b takeaways

1. **Go pipe verified** — harness → sender → relay → receiver → player works; overhead 1.02× on all runs.
2. **Misses = drops at delay_ms=200** — exactly 34 (A) and 81 (B), matching relay drop counts; passthrough cannot recover loss.
3. **Ready for Step 1** — replace raw forward with custom DATA header (`EncodePacket` / `DecodeHeader`).
