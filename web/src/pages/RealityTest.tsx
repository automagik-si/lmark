import { useCallback, useEffect, useRef, useState } from "react";
import type { RealityNextResponse, RealityVoteResponse } from "../types";
import { getVoterID } from "../voter";

interface Props {
  onOpenRun: (id: string) => void;
  onOpenArena: () => void;
  onOpenLeaderboard: () => void;
  onOpenMethodology: () => void;
}

const GIVEAWAY_CUES = [
  { id: "lighting", label: "Lighting / Specular" },
  { id: "geometry", label: "Geometry / Silhouette" },
  { id: "fluids", label: "Rain / Water / Steam" },
  { id: "motion", label: "Motion / Camera" },
  { id: "physics", label: "Physics / Optics" },
];

export function RealityTest({ onOpenRun, onOpenArena, onOpenLeaderboard, onOpenMethodology }: Props) {
  const voterID = useRef(getVoterID()).current;
  const [clip, setClip] = useState<RealityNextResponse | null>(null);
  const [reveal, setReveal] = useState<RealityVoteResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [progress, setProgress] = useState(0);
  const [unlocked, setUnlocked] = useState(false);
  const [paused, setPaused] = useState(false);
  const [cue, setCue] = useState("");
  const [cueAtS, setCueAtS] = useState(0);
  const [sessionStats, setSessionStats] = useState({ judged: 0, correct: 0, streak: 0 });
  const startWallRef = useRef<number>(Date.now());
  const videoRef = useRef<HTMLVideoElement>(null);

  const loadNext = useCallback(
    (allowRepeats = false) => {
      setLoading(true);
      setReveal(null);
      setProgress(0);
      setUnlocked(false);
      setPaused(false);
      setCue("");
      setCueAtS(0);
      startWallRef.current = Date.now();
      const params = new URLSearchParams();
      params.set("voter", voterID);
      if (allowRepeats) params.set("allow_repeats", "1");
      fetch(`/api/v1/reality/next?${params.toString()}`)
        .then((r) => r.json())
        .then((d: RealityNextResponse) => setClip(d))
        .catch(() => setClip({ available: false, reason: "Failed to reach Realism-Bench API." }))
        .finally(() => setLoading(false));
    },
    [voterID]
  );

  useEffect(() => {
    loadNext(false);
  }, [loadNext]);

  const submitGuess = useCallback(
    async (guess: "real" | "ai") => {
      if (!clip?.challenge_id || submitting || reveal || !unlocked) return;
      setSubmitting(true);
      try {
        const watchMs = Math.max(0, Date.now() - startWallRef.current);
        const resp = await fetch("/api/v1/reality/vote", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            challenge_id: clip.challenge_id,
            guess,
            watch_ms: watchMs,
            giveaway_cue: cue,
            giveaway_at_s: cueAtS,
            voter: voterID,
          }),
        });
        if (!resp.ok) return;
        const data: RealityVoteResponse = await resp.json();
        setReveal(data);
        setSessionStats((prev) => ({
          judged: prev.judged + 1,
          correct: prev.correct + (data.correct ? 1 : 0),
          streak: data.correct ? prev.streak + 1 : 0,
        }));
      } finally {
        setSubmitting(false);
      }
    },
    [clip, submitting, reveal, unlocked, cue, cueAtS, voterID]
  );

  // Keyboard shortcuts: R = Real Camera, C = AI Code, N/Enter = Next, Space = Pause/Play
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement) return;
      const k = e.key.toLowerCase();
      if (k === " ") {
        e.preventDefault();
        const v = videoRef.current;
        if (v) {
          if (v.paused) {
            v.play().catch(() => {});
            setPaused(false);
          } else {
            v.pause();
            setPaused(true);
          }
        }
      } else if (!reveal && unlocked) {
        if (k === "r") submitGuess("real");
        else if (k === "c") submitGuess("ai");
      } else if (reveal && (k === "n" || k === "enter")) {
        loadNext(false);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [reveal, unlocked, submitGuess, loadNext]);

  function handleTimeUpdate() {
    const v = videoRef.current;
    if (!v || !v.duration || !Number.isFinite(v.duration)) return;
    const pct = Math.min(100, (v.currentTime / v.duration) * 100);
    setProgress(pct);
    // Unlock after watching >= 85% of clip or >= 6 seconds
    if (!unlocked && (pct >= 85 || v.currentTime >= 6.0)) {
      setUnlocked(true);
    }
  }

  function handleVideoEnded() {
    setUnlocked(true);
    setProgress(100);
    const v = videoRef.current;
    if (v) {
      v.currentTime = 0;
      v.play().catch(() => {});
    }
  }

  function toggleCue(id: string) {
    if (cue === id) {
      setCue("");
      setCueAtS(0);
    } else {
      setCue(id);
      const t = videoRef.current?.currentTime ?? 0;
      setCueAtS(Math.round(t * 10) / 10);
    }
  }

  if (loading) {
    return (
      <div className="cinema-wrap">
        <div className="empty-state">Loading next blind clip…</div>
      </div>
    );
  }

  if (!clip || !clip.available) {
    return (
      <div className="cinema-wrap">
        <div className="card" style={{ width: "100%", maxWidth: 720 }}>
          <div className="empty-state">
            {clip?.all_done ? (
              <>
                <span className="badge good" style={{ marginBottom: 12 }}>
                  ✓ {clip.judged_by_voter ?? 0} / {clip.total_clips ?? 0} JUDGED
                </span>
                <h2 style={{ margin: "0 0 8px", color: "var(--text)" }}>All caught up!</h2>
                <p style={{ maxWidth: 520, margin: "0 auto" }}>
                  {clip.reason || "You've judged every available clip."}
                </p>
                <div style={{ marginTop: 20, display: "flex", gap: 10, justifyContent: "center", flexWrap: "wrap" }}>
                  <button className="btn primary" onClick={onOpenArena}>
                    Battle Models in A/B Arena →
                  </button>
                  <button className="btn" onClick={onOpenLeaderboard}>
                    View Updated Leaderboard →
                  </button>
                  <button className="btn" onClick={() => loadNext(true)}>
                    Review Clips Again
                  </button>
                </div>
              </>
            ) : (
              <>
                <h2 style={{ margin: "0 0 8px", color: "var(--text)" }}>Realism-Bench v1.0</h2>
                <p style={{ maxWidth: 520, margin: "0 auto" }}>
                  {clip?.reason || "No clips available yet."}
                </p>
                <code>npx realism-bench</code>
                <div style={{ marginTop: 18 }}>
                  <button className="btn" onClick={onOpenMethodology}>
                    Read Scientific Protocol →
                  </button>
                </div>
              </>
            )}
          </div>
        </div>
      </div>
    );
  }

  const acc = sessionStats.judged > 0 ? Math.round((sessionStats.correct / sessionStats.judged) * 100) : null;

  return (
    <div className="cinema-wrap">
      <div className="cinema-stage">
        <video
          ref={videoRef}
          key={clip.video_url}
          className="cinema-video"
          src={clip.video_url}
          autoPlay
          muted
          playsInline
          onTimeUpdate={handleTimeUpdate}
          onEnded={handleVideoEnded}
          onClick={() => {
            const v = videoRef.current;
            if (!v) return;
            if (v.paused) {
              v.play().catch(() => {});
              setPaused(false);
            } else {
              v.pause();
              setPaused(true);
            }
          }}
        />
        <div className="cinema-progress">
          <div className="cinema-progress-fill" style={{ width: `${unlocked ? 100 : progress}%` }} />
        </div>
        <div className="cinema-meta-bar">
          <div>
            <span>{clip.task_title || clip.task}</span>
            {clip.segment && clip.segment !== "full" && (
              <span className="mono" style={{ marginLeft: 8 }}>· {clip.segment}</span>
            )}
            <span className="mono" style={{ marginLeft: 8 }}>· Suite v{clip.suite_version || "1.0"}</span>
          </div>
          <div style={{ display: "flex", alignItems: "center", gap: 12 }}>
            {typeof clip.remaining === "number" && typeof clip.total_clips === "number" && clip.total_clips > 0 && (
              <span className="badge mono">
                {(clip.judged_by_voter ?? 0) + (reveal ? 1 : 0)}/{clip.total_clips} judged · {Math.max(0, clip.remaining - (reveal ? 1 : 0))} left
              </span>
            )}
            <span>{paused ? "Paused (Space)" : unlocked ? "Ready to judge" : "Watch clip to unlock…"}</span>
            {sessionStats.judged > 0 && (
              <span className="mono" style={{ color: "var(--text)" }}>
                {acc}% ({sessionStats.correct}/{sessionStats.judged}) · 🔥 {sessionStats.streak}
              </span>
            )}
          </div>
        </div>
      </div>

      {!reveal ? (
        <>
          <h1 className="reality-question">
            Was this filmed with a real camera, or generated purely by AI code?
          </h1>

          <div className="reality-actions">
            <button
              className="reality-btn"
              disabled={!unlocked || submitting}
              onClick={() => submitGuess("real")}
            >
              <span>Real Camera</span>
              <span className="muted mono">Key R · Authentic footage</span>
            </button>
            <button
              className="reality-btn ai"
              disabled={!unlocked || submitting}
              onClick={() => submitGuess("ai")}
            >
              <span>AI Code</span>
              <span className="muted mono">Key C · Pure procedural WebGL/WebGPU</span>
            </button>
          </div>

          <div className="cue-row">
            <span className="muted">Optional tell (marks timestamp):</span>
            {GIVEAWAY_CUES.map((c) => (
              <button
                key={c.id}
                className={`cue-chip ${cue === c.id ? "active" : ""}`}
                onClick={() => toggleCue(c.id)}
              >
                {c.label}
              </button>
            ))}
          </div>
        </>
      ) : (
        <div className={`reveal-banner ${reveal.correct ? "correct" : "fooled"}`}>
          <div>
            <div style={{ display: "flex", alignItems: "center", gap: 10, marginBottom: 6 }}>
              <span className={`badge ${reveal.correct ? "good" : "accent"}`}>
                {reveal.correct ? "✓ CORRECT" : "✕ FOOLED"}
              </span>
              <strong style={{ fontSize: 16 }}>
                {reveal.is_real ? "Real Camera Footage" : "Pure Procedural AI Code"}
              </strong>
            </div>
            {reveal.is_real && reveal.real_take ? (
              <div className="muted">
                Camera: <span className="mono">{reveal.real_take.camera_info || "Real reference camera take"}</span>
              </div>
            ) : reveal.run ? (
              <div style={{ display: "flex", flexWrap: "wrap", gap: 8, alignItems: "center" }}>
                <span className="badge cyan">{reveal.run.meta.harness}</span>
                <span className="mono" style={{ fontSize: 13.5 }}>{reveal.run.meta.model}</span>
                {reveal.run.meta.effort && <span className="badge">{reveal.run.meta.effort}</span>}
                {reveal.run.eval?.avg_fps ? (
                  <span className={`badge ${reveal.run.eval.realtime ? "good" : ""}`}>
                    {reveal.run.eval.avg_fps.toFixed(1)} FPS · {reveal.run.eval.realtime ? "Real-Time" : "Offline"}
                  </span>
                ) : null}
                <span className="muted">by {reveal.run.meta.user}</span>
              </div>
            ) : null}
          </div>

          <div style={{ display: "flex", gap: 10, alignItems: "center" }}>
            {reveal.run && (
              <button className="btn" onClick={() => onOpenRun(reveal.run!.meta.id)}>
                Inspect Proof &amp; Off-Rail →
              </button>
            )}
            <button className="btn primary" onClick={() => loadNext(false)}>
              Next Clip (N) →
            </button>
          </div>
        </div>
      )}
    </div>
  );
}
