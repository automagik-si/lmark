# RFC-0047: Demo, explorer and first working build

- **Status:** Draft (stub)
- **Version:** lmark/0.4 capture, 2.0 game modes
- **Prerequisites:** RFC-0002, RFC-0008, RFC-0016, RFC-0017. Game modes also require RFC-0039.

## Summary

Show what the agent built, how the build evolved and when it first worked.

## Scope (Arca decision)

Link the video and timed screenshots of the scored pass to its measured run and input timeline. Keep the unscored demo and interactive explorer separately accessible. Include the agent session replay and a build time-lapse from shadow snapshots taken outside the workspace.

Replay the snapshots through the applicable gate in order. Report the interval from the last observed failure to the first pass. If the first snapshot passes, use run start as the lower bound. If none passes, report “never observed”. RFC-0039 supplies the gate and playback contract for games in 2.0.

## Dissent

This scope was added after the council synthesis.

## To be specified

Snapshot cadence, clock alignment, handling missing snapshots, capture formats and a replayable example with independently verified bounds.

## References

- [Decision brief and coverage review](../docs/decisions/2026-11-28-astra-brainstorm.md#proposed-rfc-scope)
