# RUNLOG

All runs: `python run.py --profile ... --delay_ms N --sender_cmd sender.exe --receiver_cmd receiver.exe`  
(Go implementation: FEC block=4, sparse NACK, custom 9-byte header + 160B payload)

## Baseline (reference — naive C passthrough, not built)

Expected INVALID on both profiles at low delay_ms.

## Go implementation experiments

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| 1 | A | 82 | 0.80 | 1.35x | YES | FEC-4 + sparse NACK |
| 2 | A | 82 | 1.13 | 1.35x | NO | seed variance |
| 3 | A | 85 | 0.73 | 1.35x | YES | recommended for A |
| 4 | A | 80 | 1.27 | 1.35x | NO | below safe margin |
| 5 | B | 120 | 2.67 | 1.35x | NO | 5% loss, needs higher delay or tuning |
| 6 | B | 120 | 1.87 | 1.43x | NO | FEC block=3 test |
| 7 | A | 85 | 0.73 | 1.43x | YES | FEC block=3 (also valid) |

## Recommended grading commands

```bash
cd systems_handout
make
python3 run.py --profile profiles/A.json --delay_ms 85
python3 run.py --profile profiles/B.json --delay_ms 140   # tune upward if INVALID
```

---

## Step 1 — Custom DATA protocol only (sanity pipe, 2026-07-23)

Stripped FEC/NACK/jitter buffer; sender wraps harness frames in 9-byte DATA header, receiver unwraps and forwards immediately.

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| S1.1 | A | 200 | 2.27 | 1.06x | NO | 34 misses = 34 relay drops; protocol pipe OK |
| S1.2 | B | 200 | 1.20 | 1.37x | NO | no recovery; relay dups inflate uplink pkts |

**Takeaway:** End-to-end encode/decode works; loss still drives misses. Next: Step 2 jitter buffer + scheduled playout.

---

## Step 2 — Jitter buffer + scheduled playout (2026-07-23)

Receiver: `map[seq]payload` + mutex; recv goroutine ingests DATA (skip dupes); playout goroutine sleeps until `T0 + DELAY_MS + i*20ms` then delivers. Sender unchanged (Step 1 DATA only).

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| S2.1 | A | 200 | 2.67 | 1.06x | NO | ~34 relay drops + few timing; buffers late arrivals |
| S2.2 | A | 40 | 34.87 | 1.06x | NO | delay budget too tight for 10–40ms relay jitter |
| S2.3 | B | 200 | 5.60 | 1.06x | NO | 81 drops dominate; no FEC/NACK yet |

**Takeaway:** Jitter buffer fixes playout scheduling (no more 100% miss from deadline timing); losses still cause misses. Next: Step 3 FEC.

---

## Step 3 — FEC XOR parity (N=6, 2026-07-23)

Sender emits one `TypeFEC` parity packet per 6 DATA frames; receiver reconstructs a single missing frame per block before playout.

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| S3.1 | A | 200 | 0.53 | 1.23x | YES | down from 2.67% (S2.1); 8 misses vs ~40 drops |
| S3.2 | B | 200 | 1.47 | 1.23x | NO | down from 5.60% (S2.3); multi-loss blocks still miss |

**Takeaway:** FEC recovers most single losses under 2× budget (~1.23×). Profile B still needs NACK (Step 4) or higher delay.
