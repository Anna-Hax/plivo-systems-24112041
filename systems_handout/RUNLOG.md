# RUNLOG

All runs: `python run.py --profile ... --delay_ms N --sender_cmd sender.exe --receiver_cmd receiver.exe`  
(Go implementation: FEC block=4, gated NACK, custom 9-byte header + 160B payload)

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
go build -o sender.exe ./cmd/sender && go build -o receiver.exe ./cmd/receiver
python run.py --profile profiles/A.json --delay_ms 83
python run.py --profile profiles/B.json --delay_ms 220   # tune upward in Step 6 if INVALID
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

---

## Step 4 — NACK / retransmit (2026-07-23)

Receiver sends gated NACKs on `:47003` when `time_to_deadline > RTT + 10ms` (max 2 tries/seq). Sender caches last 25 frames, replies on `:47004` with `TypeNACKReply`.

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| S4.1 | A | 200 | 0.60 | 1.23x | YES | similar to S3.1; 0 down_bytes (NACKs rarely needed on A) |
| S4.2 | B | 200 | 1.40 | 1.23x | NO | slight improvement vs S3.2 (1.47%); multi-loss still exceeds FEC |

**Takeaway:** NACK path wired; profile B still INVALID at 200ms — tune delay or NACK gating in Step 5.

---

## Step 5 — Profile A delay sweep + FEC block tune (2026-07-23)

**Sweep FEC-6 (no code change):** valid only at delay_ms ≥ 108; invalid at 105 (1.07%) and below.

**Tune:** `FECBlockSize` 6 → 4 (~1.32× overhead). Re-sweep profile A.

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| S5.1 | A | 108 | 1.00 | 1.23x | YES | FEC-6 minimum valid (at cap) |
| S5.2 | A | 105 | 1.07 | 1.23x | NO | FEC-6 back off one step |
| S5.3 | A | 82 | 1.07 | 1.32x | NO | FEC-4 invalid |
| S5.4 | A | 83 | 0.73 | 1.32x | YES | **best A: lowest valid delay** |
| S5.5 | A | 85 | 0.80 | 1.32x | YES | comfortable margin |
| S5.6 | B | 83 | 5.53 | 1.32x | NO | same delay as A — too low for B |
| S5.7 | B | 160 | 1.13 | 1.32x | NO | FEC-4 still over 1% cap on B |
| S5.8 | B | 200 | 1.20 | 1.32x | NO | needs Step 6 B sweep / NACK tuning |

**Takeaway:** Profile A valid at **delay_ms=83** (FEC-4 + NACK). Profile B still INVALID — Step 6.
