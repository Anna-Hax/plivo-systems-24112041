# Project rules: Flaky Network (real-time UDP transport assignment)

You are working inside a graded systems assignment with a hard time budget and
a harness that produces objective, measurable results every run. Follow these
rules on every turn, without exception.

## Never touch these files
- run.py, relay.py, endpoints.py, common.py, score.py, and anything in profiles/
  are harness files and will be REPLACED with originals at grading time.
  Editing them wastes time and changes nothing at grading. Do not modify,
  "improve", or work around them. If something in them seems broken, say so —
  don't patch it.

## Fixed interface — do not change or reinterpret
- Harness -> sender: UDP 127.0.0.1:47010, one 160-byte frame every 20ms,
  wire format `[4-byte big-endian uint32 seq][160-byte payload]`.
- Receiver -> harness player: UDP 127.0.0.1:47020, SAME fixed format. Each
  frame i must be delivered by deadline `T0 + DELAY_MS + i*20ms`.
- Sender<->relay is 47001/47002; optional feedback path 47003/47004.
- Wire format between sender and receiver (through the relay) is ours to
  design — but never invent traffic outside these ports. No side channels.
- Env vars T0, DURATION_S, DELAY_MS are provided to both processes at runtime.
- Standard library only (sockets, threads, time). No networking frameworks
  or third-party crates/packages for the core transport logic.

## Scope discipline — one mechanism per turn
- Only implement what was explicitly asked for in this turn (e.g. "just FEC",
  "just the jitter buffer", "just NACK gating"). Do not opportunistically
  refactor, add mechanisms, or "while I'm here" touch unrelated logic.
- If a change requires touching another subsystem to work, stop and say so
  instead of silently expanding scope.

## Always measure, never assert
- After ANY code change, you must actually run:
  `make && python3 run.py --profile profiles/A.json --delay_ms <current_value>`
  and also on profiles/B.json, and report the real output (miss %, bandwidth
  overhead ratio, delay_ms) before claiming the change worked.
- Never say a fix "should work" or "should improve X" without having run the
  harness and pasted the actual numbers. If you haven't run it yet, say that
  explicitly instead of describing expected results as if they're observed.
- Compute and print bandwidth overhead ratio (total bytes through relay both
  directions, including feedback/ARQ traffic and later-dropped bytes / raw
  stream bytes) every run — don't estimate it, measure it in code.

## Hard constraints to protect at all times
1. Deadline-miss rate must stay <= 1%. A run above this is INVALID regardless
   of delay_ms — never present an invalid run as a success.
2. Bandwidth overhead (all relay traffic, both directions) must stay <= 2.0x
   raw stream size. Any mechanism (FEC, NACK/ARQ, ACKs, heartbeats) counts
   against this budget — account for it explicitly, don't treat feedback
   traffic as free.
3. Within 1 and 2, minimize --delay_ms. Never propose lowering delay_ms
   without first confirming the run stays valid at that value on BOTH
   profiles/A.json and profiles/B.json.

## Generalize, don't overfit
- We are graded on unseen profiles. Do not hardcode constants tuned to look
  good on profile A or B specifically (e.g. a magic buffer size that just
  happens to survive A's exact loss pattern). Prefer buffer sizing / gating
  thresholds derived from values measured at runtime (RTT estimate, observed
  jitter distribution, observed burst-loss length) over fixed guesses.
- When proposing a tuning change, explain the *mechanism* reason it should
  generalize, not just that it improved the last run's number.

## Correctness / systems hygiene
- Sender's 20ms send cadence must never block on network I/O.
- Receiver's playout timer must never block on receive I/O.
- Be explicit about buffer ownership and lifetime across goroutines/threads.
- Be explicit and correct about network byte order at every custom protocol
  boundary (this is our own wire format — get it right, don't guess).
- Do not rely on graceful shutdown for correctness — processes are killed at
  DURATION_S; state must be consistent under an abrupt kill.

## Logging discipline
- Every experiment (successful or not) gets one entry appended to `docs/RUNLOG.md`:
  profile, delay_ms, miss %, overhead ratio, what changed, why. Do this
  automatically after every harness run in this project — don't wait to be
  asked, and don't skip failed/invalid runs (those are informative too).
- Before proposing a new experiment, read the existing `docs/RUNLOG.md` so we don't
  repeat a configuration already tried.

## End-of-session deliverables
- `docs/NOTES.md`: max 10 sentences — design summary, the delay_ms we should be
  graded at, and what's known to break it. Keep it that short on purpose.
- `docs/SUMMARY.html`: written by you (the agent) at the end, summarizing the
  architecture and design decisions at a systems level, grounded in what
  `docs/RUNLOG.md` and the final diffs actually show — not what was originally
  planned if it changed along the way.

## Before declaring done
- Explicitly argue against your own current implementation: where could it
  fail the 1% miss-rate or 2.0x bandwidth cap on a profile with worse/burstier
  loss than A or B? Propose the smallest fix that closes that gap, and note
  the tradeoff if you don't implement it due to time.
