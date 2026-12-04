import { useCallback, useEffect, useRef, useState } from "react";
import type { ArenaPairResponse, ArenaVoteResponse, RealTake, RunBundle, TaskItem } from "../types";
import { formatTime, formatUSD, formatWh } from "../types";
import { getVoterID } from "../voter";

interface Props {
  initialTask: string;
  onOpenRun: (id: string) => void;
  onOpenLeaderboard: () => void;
  onOpenReality: () => void;
}

export function Arena({ initialTask, onOpenRun, onOpenLeaderboard, onOpenReality }: Props) {
  const voterID = useRef(getVoterID()).current;
  const [tasks, setTasks] = useState<TaskItem[]>([]);
  const [task, setTask] = useState(initialTask);
  const [pair, setPair] = useState<ArenaPairResponse | null>(null);
  const [reveal, setReveal] = useState<ArenaVoteResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [submitting, setSubmitting] = useState(false);
  const [unlocked, setUnlocked] = useState(false);
  const [fooledA, setFooledA] = useState(false);
  const [fooledB, setFooledB] = useState(false);
  const vidA = useRef<HTMLVideoElement>(null);
  const vidB = useRef<HTMLVideoElement>(null);

  useEffect(() => {
    fetch("/api/v1/tasks")
      .then((r) => r.json())
      .then((d) => setTasks(d.tasks || []))
      .catch(() => {});
  }, []);

  const loadPair = useCallback(
    (selectedTask: string, allowRepeats = false) => {
      setLoading(true);
      setReveal(null);
      setUnlocked(false);
      setFooledA(false);
      setFooledB(false);
      const params = new URLSearchParams();
      if (selectedTask) params.set("task", selectedTask);
      params.set("voter", voterID);
      if (allowRepeats) params.set("allow_repeats", "1");
      fetch(`/api/v1/arena/pair?${params.toString()}`)
        .then((r) => r.json())
        .then((d: ArenaPairResponse) => setPair(d))
        .catch(() => setPair({ available: false, reason: "Failed to load blind pair." }))
        .finally(() => setLoading(false));
    },
    [voterID]
  );

  useEffect(() => {
    loadPair(task, false);
  }, [task, loadPair]);

  const syncReplay = useCallback(() => {
    [vidA.current, vidB.current].forEach((v) => {
      if (v) {
        v.currentTime = 0;
        v.play().catch(() => {});
      }
    });
  }, []);

  const togglePause = useCallback(() => {
    const a = vidA.current;
    const b = vidB.current;
    if (!a || !b) return;
    if (a.paused) {
      a.play().catch(() => {});
      b.play().catch(() => {});
    } else {
      a.pause();
      b.pause();
    }
  }, []);

  const vote = useCallback(
    async (outcome: "A" | "B" | "tie") => {
      if (!pair?.pair_id || submitting || reveal || !unlocked) return;
      setSubmitting(true);
      try {
        const resp = await fetch("/api/v1/arena/vote", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({
            pair_id: pair.pair_id,
            outcome,
            fooled_a: fooledA,
            fooled_b: fooledB,
            voter: voterID,
          }),
        });
        if (!resp.ok) return;
        const data: ArenaVoteResponse = await resp.json();
        setReveal(data);
      } finally {
        setSubmitting(false);
      }
    },
    [pair, submitting, reveal, unlocked, fooledA, fooledB, voterID]
  );

  // Keyboard shortcuts: A / B / T to vote, Space pause, N/Enter next
  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (e.target instanceof HTMLInputElement || e.target instanceof HTMLTextAreaElement || e.target instanceof HTMLSelectElement) {
        return;
      }
      const k = e.key.toLowerCase();
      if (k === " ") {
        e.preventDefault();
        togglePause();
      } else if (!reveal && unlocked) {
        if (k === "a") vote("A");
        else if (k === "b") vote("B");
        else if (k === "t") vote("tie");
      } else if (reveal && (k === "n" || k === "enter")) {
        loadPair(task, false);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, [reveal, unlocked, vote, togglePause, loadPair, task]);

  return (
    <div>
      <div className="header-row">
        <div>
          <h1>Blind A/B Visual Craft Compare</h1>
          <p className="subtitle">
            Pick which clip has stronger visual craft &amp; photorealism. Choosing A or B ranks relative quality only — it <strong>never</strong> marks a clip as &ldquo;fooled for reality&rdquo; unless you explicitly check the box below.
          </p>
        </div>
        <div className="filters" style={{ marginBottom: 0 }}>
          {pair && typeof pair.total_pairs === "number" && pair.total_pairs > 0 && (
            <span className="stat-pill">
              Matchups{" "}
              <strong>
                {(pair.judged_by_voter ?? 0) + (reveal ? 1 : 0)}/{pair.total_pairs}
              </strong>
            </span>
          )}
          <select className="select" value={task} onChange={(e) => setTask(e.target.value)}>
            <option value="">All Scenes</option>
            {tasks.filter((t) => t.kind === "scene" || t.runs > 0).map((t) => (
              <option key={t.id} value={t.id}>
                {t.title} ({t.runs})
              </option>
            ))}
          </select>
          <button className="btn" onClick={() => loadPair(task, false)}>
            Skip / New Pair
          </button>
        </div>
      </div>

      {loading ? (
        <div className="card">
          <div className="empty-state">Matching blind pair…</div>
        </div>
      ) : !pair || !pair.available ? (
        <div className="card">
          <div className="empty-state">
            {pair?.all_done ? (
              <>
                <span className="badge good" style={{ marginBottom: 12 }}>
                  ✓ {pair.judged_by_voter ?? 0} / {pair.total_pairs ?? 0} MATCHUPS JUDGED
                </span>
                <h2 style={{ margin: "0 0 8px", color: "var(--text)" }}>All caught up!</h2>
                <p style={{ maxWidth: 520, margin: "0 auto" }}>
                  {pair.reason || "You've judged every unique A/B matchup for this filter."}
                </p>
                <div style={{ marginTop: 20, display: "flex", gap: 10, justifyContent: "center", flexWrap: "wrap" }}>
                  <button className="btn primary" onClick={onOpenLeaderboard}>
                    View Updated Leaderboard →
                  </button>
                  <button className="btn" onClick={onOpenReality}>
                    Rate Single Clips (1–5) →
                  </button>
                  <button className="btn" onClick={() => loadPair(task, true)}>
                    Judge Matchups Again
                  </button>
                </div>
              </>
            ) : (
              <>
                <div>{pair?.reason || "No pair available yet."}</div>
                <code>npx realism-bench</code>
              </>
            )}
          </div>
        </div>
      ) : (
        <>
          <div className="arena-grid">
            <div className={`video-panel ${reveal?.outcome === "A" ? "winner" : ""}`}>
              <div className="video-head">
                <strong>
                  Clip A {reveal?.outcome === "A" ? "· ★ Better Craft" : ""}
                </strong>
                <div style={{ display: "flex", gap: 6, alignItems: "center" }}>
                  {reveal?.fooled_a && <span className="badge accent">Marked Real</span>}
                  <span className="badge mono">
                    {reveal
                      ? reveal.is_real_a
                        ? "REAL CAMERA"
                        : `${reveal.reveal_a?.meta.harness} · ${reveal.reveal_a?.meta.model}`
                      : "BLIND"}
                  </span>
                </div>
              </div>
              <video
                ref={vidA}
                className="video-el"
                src={pair.side_a?.video_url}
                autoPlay
                loop
                muted
                playsInline
                onTimeUpdate={(e) => {
                  const v = e.currentTarget;
                  if (!unlocked && v.duration && (v.currentTime / v.duration >= 0.65 || v.currentTime >= 4.5)) {
                    setUnlocked(true);
                  }
                }}
              />
              {reveal && (
                <SideReveal
                  isReal={reveal.is_real_a}
                  run={reveal.reveal_a}
                  realTake={reveal.real_take_a}
                  onOpenRun={onOpenRun}
                />
              )}
            </div>

            <div className={`video-panel ${reveal?.outcome === "B" ? "winner" : ""}`}>
              <div className="video-head">
                <strong>
                  Clip B {reveal?.outcome === "B" ? "· ★ Better Craft" : ""}
                </strong>
                <div style={{ display: "flex", gap: 6, alignItems: "center" }}>
                  {reveal?.fooled_b && <span className="badge accent">Marked Real</span>}
                  <span className="badge mono">
                    {reveal
                      ? reveal.is_real_b
                        ? "REAL CAMERA"
                        : `${reveal.reveal_b?.meta.harness} · ${reveal.reveal_b?.meta.model}`
                      : "BLIND"}
                  </span>
                </div>
              </div>
              <video
                ref={vidB}
                className="video-el"
                src={pair.side_b?.video_url}
                autoPlay
                loop
                muted
                playsInline
              />
              {reveal && (
                <SideReveal
                  isReal={reveal.is_real_b}
                  run={reveal.reveal_b}
                  realTake={reveal.real_take_b}
                  onOpenRun={onOpenRun}
                />
              )}
            </div>
          </div>

          <div className="controls-bar">
            <span className="badge accent">{pair.task}</span>
            {pair.segment && pair.segment !== "full" && <span className="badge mono">{pair.segment}</span>}
            <button className="btn" onClick={syncReplay}>↻ Sync Replay Both</button>
            <button className="btn" onClick={togglePause}>⏯ Pause / Play (Space)</button>
            {!unlocked && !reveal && (
              <span className="muted">Watch ≥ 4.5s to unlock voting…</span>
            )}
            {reveal && (
              <>
                <span className="badge good">
                  {reveal.fooled_a || reveal.fooled_b
                    ? `Craft: ${reveal.outcome === "tie" ? "Tie" : `Clip ${reveal.outcome}`} · Reality check recorded`
                    : `Craft: ${reveal.outcome === "tie" ? "Tie" : `Clip ${reveal.outcome}`} · Neither marked real (0% fooled)`}
                </span>
                <button className="btn primary" onClick={() => loadPair(task, false)}>
                  Next Blind Pair (N) →
                </button>
              </>
            )}
          </div>

          {!reveal && (
            <div className="arena-vote-box">
              <div style={{ textAlign: "center", fontWeight: 600, fontSize: 16 }}>
                Which clip has stronger visual craft &amp; is closer to photorealism?
              </div>

              <div className="vote-bar vote-bar-3">
                <button className="vote-btn" disabled={!unlocked || submitting} onClick={() => vote("A")}>
                  <span>Clip A is Better</span>
                  <span className="muted mono">Key A · Higher craft (even if still CGI)</span>
                </button>
                <button className="vote-btn" disabled={!unlocked || submitting} onClick={() => vote("tie")}>
                  <span>Tie / Equal Quality</span>
                  <span className="muted mono">Key T · Same visual tier</span>
                </button>
                <button className="vote-btn" disabled={!unlocked || submitting} onClick={() => vote("B")}>
                  <span>Clip B is Better</span>
                  <span className="muted mono">Key B · Higher craft (even if still CGI)</span>
                </button>
              </div>

              <div className="reality-check-panel">
                <div className="reality-check-head">
                  <strong>Optional Reality Check — did either clip actually look like real camera footage?</strong>
                  <span className="muted">
                    Leave unchecked if both still look clearly synthetic / CGI (default).
                  </span>
                </div>
                <div className="reality-check-toggles">
                  <label className={`check-pill ${fooledA ? "checked" : ""}`}>
                    <input
                      type="checkbox"
                      checked={fooledA}
                      onChange={(e) => setFooledA(e.target.checked)}
                    />
                    <span>Clip A genuinely looked like real camera footage</span>
                  </label>
                  <label className={`check-pill ${fooledB ? "checked" : ""}`}>
                    <input
                      type="checkbox"
                      checked={fooledB}
                      onChange={(e) => setFooledB(e.target.checked)}
                    />
                    <span>Clip B genuinely looked like real camera footage</span>
                  </label>
                </div>
              </div>
            </div>
          )}
        </>
      )}
    </div>
  );
}

function SideReveal({
  isReal,
  run,
  realTake,
  onOpenRun,
}: {
  isReal: boolean;
  run?: RunBundle | null;
  realTake?: RealTake | null;
  onOpenRun: (id: string) => void;
}) {
  if (isReal) {
    return (
      <div style={{ padding: "12px 16px", borderTop: "1px solid var(--border)", display: "flex", justifyContent: "space-between", alignItems: "center" }}>
        <div>
          <span className="badge accent">Real Camera Footage</span>
          <div className="muted" style={{ marginTop: 4 }}>{realTake?.camera_info || "Ground-truth real camera take"}</div>
        </div>
      </div>
    );
  }
  if (!run) return null;
  return (
    <div style={{ padding: "12px 16px", borderTop: "1px solid var(--border)", display: "flex", justifyContent: "space-between", alignItems: "center", gap: 10 }}>
      <div>
        <div style={{ fontWeight: 600 }}>
          {run.meta.model} {run.meta.effort ? `(${run.meta.effort})` : ""}
        </div>
        <div className="muted mono" style={{ fontSize: 12 }}>
          {run.meta.user} · {run.meta.harness} · {formatTime(run.meta.wall_s)}
          {run.meta.energy?.energy_wh ? ` · ⚡ ${formatWh(run.meta.energy.energy_wh)}` : run.meta.usage?.cost_usd ? ` · ${formatUSD(run.meta.usage.cost_usd)}` : ""}
          {run.eval?.avg_fps ? ` · ${run.eval.avg_fps.toFixed(1)} FPS (${run.eval.realtime ? "RT" : "Offline"})` : ""}
        </div>
      </div>
      <button className="btn" onClick={() => onOpenRun(run.meta.id)}>
        Inspect Run →
      </button>
    </div>
  );
}
