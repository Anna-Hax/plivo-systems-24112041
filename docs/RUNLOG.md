# RUNLOG

All runs: `python run.py --profile ... --delay_ms N --sender_cmd sender.exe --receiver_cmd receiver.exe`  
(Go implementation: FEC block=4, gated NACK, custom 9-byte header + 160B payload)

## Final results (Step 7 implementation — fresh harness runs, 2026-07-23)

| Profile | delay_ms | miss% | overhead | Result | Source |
|---------|----------|-------|----------|--------|--------|
| A | 83 | 0.73 | 1.32x | VALID | Final validation run (this session) |
| B | 165 | 1.00 | 1.54x | VALID | Final validation run (this session) |

Lowest delay_ms that scored VALID on each profile in logged experiments: **A=83** (S5.4, S6.10, S7.1, final validation), **B=160** (S6.8, S6.9; S7.2 at 160 scored INVALID at 1.13%).

## Recommended grading commands

```bash
cd systems_handout
go build -o sender.exe ./cmd/sender && go build -o receiver.exe ./cmd/receiver
python run.py --profile profiles/A.json --delay_ms 83 --sender_cmd ./sender.exe --receiver_cmd ./receiver.exe
python run.py --profile profiles/B.json --delay_ms 165 --sender_cmd ./sender.exe --receiver_cmd ./receiver.exe
```

---

## Verification audit

Numbers in tables below are **retained as originally logged**; do not treat unverified rows as re-measured in this session.

**Verified against terminal output in this session:** S6.1, S6.2 (skipped — no SCORE), S6.3, S6.5–S6.10, S7.1–S7.3, Final validation (A@83, B@165).

**Not verified in this session** (logged in prior sessions; no terminal output available here): early “Go implementation experiments” table (#1–7), Step 1 (S1.1–S1.2), Step 2 (S2.1–S2.3), Step 3 (S3.1–S3.2), Step 4 (S4.1–S4.2), Step 5 (S5.1–S5.8).

**Discrepancy flagged:** S6.4 lists miss% **2.27** for B@120; the B@120 post-fix run captured in this session’s terminal showed **43 misses (2.87%)**, overhead **1.75x** — entry left unchanged per “do not rewrite past entries”; treat S6.4 miss% as unverified / possibly mistyped.

---

## Baseline (reference — naive C passthrough, not built)

Expected INVALID on both profiles at low delay_ms.

## Go implementation experiments

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| 1 | A | 82 | 0.80 | 1.35x | YES | FEC-4 + sparse NACK [unverified this session] |
| 2 | A | 82 | 1.13 | 1.35x | NO | seed variance [unverified this session] |
| 3 | A | 85 | 0.73 | 1.35x | YES | recommended for A [unverified this session] |
| 4 | A | 80 | 1.27 | 1.35x | NO | below safe margin [unverified this session] |
| 5 | B | 120 | 2.67 | 1.35x | NO | 5% loss, needs higher delay or tuning [unverified this session] |
| 6 | B | 120 | 1.87 | 1.43x | NO | FEC block=3 test [unverified this session] |
| 7 | A | 85 | 0.73 | 1.43x | YES | FEC block=3 (also valid) [unverified this session] |

---

## Step 1 — Custom DATA protocol only (2026-07-23)

Stripped FEC/NACK/jitter buffer; sender wraps harness frames in 9-byte DATA header, receiver unwraps and forwards immediately.

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| S1.1 | A | 200 | 2.27 | 1.06x | NO | 34 misses = 34 relay drops; protocol pipe OK [unverified this session] |
| S1.2 | B | 200 | 1.20 | 1.37x | NO | no recovery; relay dups inflate uplink pkts [unverified this session] |

**Takeaway:** End-to-end encode/decode works; loss still drives misses. Next: Step 2 jitter buffer + scheduled playout.

---

## Step 2 — Jitter buffer + scheduled playout (2026-07-23)

Receiver: `map[seq]payload` + mutex; recv goroutine ingests DATA (skip dupes); playout goroutine sleeps until `T0 + DELAY_MS + i*20ms` then delivers. Sender unchanged (Step 1 DATA only).

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| S2.1 | A | 200 | 2.67 | 1.06x | NO | ~34 relay drops + few timing; buffers late arrivals [unverified this session] |
| S2.2 | A | 40 | 34.87 | 1.06x | NO | delay budget too tight for 10–40ms relay jitter [unverified this session] |
| S2.3 | B | 200 | 5.60 | 1.06x | NO | 81 drops dominate; no FEC/NACK yet [unverified this session] |

**Takeaway:** Jitter buffer fixes playout scheduling (no more 100% miss from deadline timing); losses still cause misses. Next: Step 3 FEC.

---

## Step 3 — FEC XOR parity (N=6, 2026-07-23)

Sender emits one `TypeFEC` parity packet per 6 DATA frames; receiver reconstructs a single missing frame per block before playout.

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| S3.1 | A | 200 | 0.53 | 1.23x | YES | down from 2.67% (S2.1); 8 misses vs ~40 drops [unverified this session] |
| S3.2 | B | 200 | 1.47 | 1.23x | NO | down from 5.60% (S2.3); multi-loss blocks still miss [unverified this session] |

**Takeaway:** FEC recovers most single losses under 2× budget (~1.23×). Profile B still needs NACK (Step 4) or higher delay.

---

## Step 4 — NACK / retransmit (2026-07-23)

Receiver sends gated NACKs on `:47003` when `time_to_deadline > RTT + 10ms` (max 2 tries/seq). Sender caches last 25 frames, replies on `:47004` with `TypeNACKReply`.

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| S4.1 | A | 200 | 0.60 | 1.23x | YES | similar to S3.1; 0 down_bytes (NACKs rarely needed on A) [unverified this session] |
| S4.2 | B | 200 | 1.40 | 1.23x | NO | slight improvement vs S3.2 (1.47%); multi-loss still exceeds FEC [unverified this session] |

**Takeaway:** NACK path wired; profile B still INVALID at 200ms — tune delay or NACK gating in Step 5.

---

## Step 5 — Profile A delay sweep + FEC block tune (2026-07-23)

**Sweep FEC-6 (no code change):** valid only at delay_ms ≥ 108; invalid at 105 (1.07%) and below. [unverified this session — sweep narrative from prior session]

**Tune:** `FECBlockSize` 6 → 4 (~1.32× overhead). Re-sweep profile A.

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| S5.1 | A | 108 | 1.00 | 1.23x | YES | FEC-6 minimum valid (at cap) [unverified this session] |
| S5.2 | A | 105 | 1.07 | 1.23x | NO | FEC-6 back off one step [unverified this session] |
| S5.3 | A | 82 | 1.07 | 1.32x | NO | FEC-4 invalid [unverified this session] |
| S5.4 | A | 83 | 0.73 | 1.32x | YES | **best A: lowest valid delay** [unverified this session; confirmed VALID at 83 in S6.10, S7.1, final validation] |
| S5.5 | A | 85 | 0.80 | 1.32x | YES | comfortable margin [unverified this session] |
| S5.6 | B | 83 | 5.53 | 1.32x | NO | same delay as A — too low for B [unverified this session] |
| S5.7 | B | 160 | 1.13 | 1.32x | NO | FEC-4 still over 1% cap on B [unverified this session] |
| S5.8 | B | 200 | 1.20 | 1.32x | NO | needs Step 6 B sweep / NACK tuning [unverified this session] |

**Takeaway:** Profile A valid at **delay_ms=83** (FEC-4 + NACK). Profile B still INVALID — Step 6.

---

## Step 6 — Profile B sweep + adaptive NACK (2026-07-23)

**Root cause:** NACK never fired — playout loop started retry only 5ms before deadline while `canNACK` required RTT+margin (~50ms) slack. `down_bytes` was always 0.

**Fix:** (1) Adaptive jitter margin from p99 one-way delay over first 50 packets. (2) Recv-side batch NACK on FEC arrival and on DATA when block has gaps. (3) Separate NACK cutoff (`RTT + playoutLead`) vs early-wait margin. (4) Guard: don't NACK before frame could have arrived.

**Pre-fix B sweep (NACK dead):**

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| S6.1 | B | 220 | 1.27 | 1.32x | NO | down_bytes=0; verified this session |
| S6.2 | B | 260 | — | — | — | port conflict, skipped; no SCORE output |
| S6.3 | B | 300 | 1.20 | 1.32x | NO | delay alone doesn't help; verified this session |

**Post-fix B sweep:**

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| S6.4 | B | 120 | 2.27 | 1.75x | NO | early playout wait caused cascade (reverted); **discrepancy — see Verification audit** |
| S6.5 | B | 140 | 2.00 | 1.53x | NO | NACK active, delay too low; verified this session |
| S6.6 | B | 155 | 1.80 | 1.55x | NO | verified this session |
| S6.7 | B | 158 | 1.33 | 1.52x | NO | verified this session |
| S6.8 | B | 160 | 0.93 | 1.53x | YES | **lowest B valid (first run)**; verified this session |
| S6.9 | B | 160 | 1.00 | 1.52x | YES | at cap; seed variance; verified this session |
| S6.10 | A | 83 | 0.67 | 1.32x | YES | no regression after Step 6; verified this session |

**Burst-loss failure mode:** XOR FEC-4 recovers at most **one** missing frame per block. Two or more losses in the same 4-frame block are unrecoverable by FEC alone; recv-side NACK must retrieve them before deadline. If `delay_ms` is too low, the earliest seq in a block may have insufficient slack for RTT+NACK by the time the FEC parity arrives (~80ms after block start on profile B).

**Takeaway:** Profile B valid at **delay_ms=160** (FEC-4 + adaptive NACK). Profile A remains **delay_ms=83**.

---

## Step 7 — I/O hardening (2026-07-23)

**Changes:** Sender decouples harness reads from relay writes via buffered channel + dedicated `sendLoop`. Receiver moves playout NACK sends to `nackSendLoop` so playout only sleeps/takes/writes to player.

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| S7.1 | A | 83 | 0.93 | 1.32x | YES | after hardening; verified this session |
| S7.2 | B | 160 | 1.13 | 1.51x | NO | seed variance after hardening; verified this session |
| S7.3 | B | 165 | 1.00 | 1.52x | YES | verified this session (overhead 1.54x on final re-run — see Final results) |

**Takeaway:** Use **delay_ms=83** (A) and **delay_ms=165** (B) for grading commands. `go vet ./...` clean.

---

## Final validation (2026-07-23, post–Step 7)

Re-run of final implementation immediately before RUNLOG finalize:

| # | Profile | delay_ms | miss% | overhead | Valid | Notes |
|---|---------|----------|-------|----------|-------|-------|
| F1 | A | 83 | 0.73 | 1.32x | YES | 11 misses; down_bytes=0 |
| F2 | B | 165 | 1.00 | 1.54x | YES | 15 misses; down_bytes=3862B |
