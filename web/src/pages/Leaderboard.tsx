import { useEffect, useState } from "react";
import type { LeaderboardResponse, TaskItem } from "../types";
import { formatTime } from "../types";

interface Props {
  onOpenRun: (id: string) => void;
  onOpenArena: (task: string) => void;
}

export function Leaderboard({ onOpenRun, onOpenArena }: Props) {
  const [tasks, setTasks] = useState<TaskItem[]>([]);
  const [suite, setSuite] = useState("1.0");
  const [tier, setTier] = useState("");
  const [task, setTask] = useState("");
  const [realtimeOnly, setRealtimeOnly] = useState(false);
  const [completeOnly, setCompleteOnly] = useState(false);
  const [harness, setHarness] = useState("");
  const [search, setSearch] = useState("");
  const [data, setData] = useState<LeaderboardResponse | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    fetch("/api/v1/tasks")
      .then((r) => r.json())
      .then((d) => setTasks(d.tasks || []))
      .catch(() => {});
  }, []);

  useEffect(() => {
    setLoading(true);
    const params = new URLSearchParams();
    if (suite) params.set("suite", suite);
    if (tier) params.set("tier", tier);
    if (task) params.set("task", task);
    if (harness) params.set("harness", harness);
    if (realtimeOnly) params.set("realtime", "1");
    if (completeOnly && task === "") params.set("complete", "1");
    fetch(`/api/v1/leaderboard?${params.toString()}`)
      .then((r) => r.json())
      .then((d: LeaderboardResponse) => setData(d))
      .catch(() => setData(null))
      .finally(() => setLoading(false));
  }, [suite, tier, task, harness, realtimeOnly, completeOnly]);

  const rows = (data?.rows || []).filter((r) => {
    if (!search.trim()) return true;
    const q = search.toLowerCase();
    return (
      r.user.toLowerCase().includes(q) ||
      r.model.toLowerCase().includes(q) ||
      r.harness.toLowerCase().includes(q) ||
      r.task.toLowerCase().includes(q)
    );
  });

  const suiteVersions = data?.suite_versions?.length ? data.suite_versions : ["1.0"];
  const isMultiScene = task === "";
  const scenesDenom = data?.scenes_total ?? (tier === "anchored" ? 3 : tier === "cinema" ? 2 : 5);

  return (
    <div>
      <div className="header-row">
        <div>
          <h1>Realism-Bench Leaderboard</h1>
          {isMultiScene ? (
            <p className="subtitle">
              {tier === "anchored" ? (
                <>
                  <strong>Tier R Index (0–10,000)</strong>: equal-weight average across <strong>3 anchored scenes</strong> (R1–R3 · unrun scenes = 0). Click any scene tab for head-to-head.
                </>
              ) : tier === "cinema" ? (
                <>
                  <strong>Tier C Index (0–10,000)</strong>: equal-weight average across <strong>2 cinema scenes</strong> (C1–C2 · unrun scenes = 0). Click any scene tab for head-to-head.
                </>
              ) : (
                <>
                  <strong>Suite Index (0–10,000)</strong>: equal-weight across all <strong>5 scenes</strong> (20% = 2,000 pts each · unrun scenes = 0). Click any scene tab for 1-on-1 head-to-head.
                </>
              )}
            </p>
          ) : (
            <p className="subtitle">
              <strong>Head-to-Head on {task} (0–10,000)</strong>: Human Realism (6,000) · Zero-Asset &amp; Physics Gate (2,500) · Real-Time Graphics (1,500).
            </p>
          )}
        </div>
        <div className="stats-strip">
          <div className="stat-pill">
            Suite <strong>{suite === "all" ? "All" : `v${suite}`}</strong>
          </div>
          <div className="stat-pill">
            Runs <strong>{data?.total_runs ?? 0}</strong>
          </div>
          <div className="stat-pill">
            Human Votes <strong>{(data?.total_reality_votes ?? 0) + (data?.total_votes ?? 0)}</strong>
          </div>
          <button className="btn primary" onClick={() => onOpenArena(task)}>
            Open A/B Arena →
          </button>
        </div>
      </div>

      <div className="tabs">
        <button className={`tab ${tier === "" && task === "" ? "active" : ""}`} onClick={() => { setTier(""); setTask(""); }}>
          All Scenes (5)
        </button>
        <button className={`tab ${tier === "anchored" && task === "" ? "active" : ""}`} onClick={() => { setTier("anchored"); setTask(""); }}>
          Tier R · Anchored (3)
        </button>
        <button className={`tab ${tier === "cinema" && task === "" ? "active" : ""}`} onClick={() => { setTier("cinema"); setTask(""); }}>
          Tier C · Cinema (2)
        </button>
        {tasks.filter((t) => t.kind === "scene").map((t) => (
          <button
            key={t.id}
            className={`tab ${task === t.id ? "active" : ""}`}
            onClick={() => { setTask(t.id); setTier(""); }}
          >
            {t.id} <span className="muted">({t.runs})</span>
          </button>
        ))}
      </div>

      <div className="filters">
        <select className="select" value={suite} onChange={(e) => setSuite(e.target.value)}>
          {suiteVersions.map((sv) => (
            <option key={sv} value={sv}>
              Realism-Bench v{sv}
            </option>
          ))}
          <option value="all">All Suite Versions</option>
        </select>

        <input
          className="input"
          placeholder="Search model, harness, user…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />

        <select className="select" value={harness} onChange={(e) => setHarness(e.target.value)}>
          <option value="">All harnesses</option>
          <option value="agy">agy</option>
          <option value="claude">claude</option>
          <option value="codex">codex</option>
          <option value="omp">omp</option>
          <option value="dsh">dsh</option>
          <option value="custom">custom</option>
        </select>

        <button
          className={`toggle-pill ${realtimeOnly ? "active" : ""}`}
          onClick={() => setRealtimeOnly((v) => !v)}
        >
          <span>{realtimeOnly ? "✓" : "○"}</span>
          <span>Real-Time Only (≥ 30 FPS HW)</span>
        </button>

        {isMultiScene && (
          <button
            className={`toggle-pill ${completeOnly ? "active" : ""}`}
            onClick={() => setCompleteOnly((v) => !v)}
          >
            <span>{completeOnly ? "✓" : "○"}</span>
            <span>Complete Only ({scenesDenom}/{scenesDenom})</span>
          </button>
        )}
      </div>

      <div className="card">
        {loading ? (
          <div className="empty-state">Loading leaderboard…</div>
        ) : rows.length === 0 ? (
          <div className="empty-state">
            <div>
              {completeOnly
                ? `No system has completed all ${scenesDenom} scenes yet. Run the full suite:`
                : "No runs recorded for this filter yet."}
            </div>
            <code>{completeOnly ? "npx realism-bench run --all" : "npx realism-bench"}</code>
          </div>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>Rank</th>
                  <th>System</th>
                  <th>{isMultiScene ? "Suite Index" : "Scene Score"}</th>
                  {isMultiScene && <th>Scenes (R1–C2)</th>}
                  <th>Human Reality</th>
                  <th>Technical (Gate · FPS)</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => {
                  const score = r.score ?? 0;
                  const sHuman = r.score_human ?? 0;
                  const sGate = r.score_gate ?? 0;
                  const sPerf = r.score_perf ?? 0;
                  const foolRate = r.fooling_rate ?? 0;
                  const foolLo = r.fooling_ci_low ?? 0;
                  const foolHi = r.fooling_ci_high ?? 0;
                  const scDone = r.scenes_completed ?? 0;
                  const scTotal = r.scenes_total ?? scenesDenom;
                  const isComplete = scTotal > 0 && scDone >= scTotal;

                  return (
                    <tr key={`${r.system_key}:${r.task}`} className={r.is_reality ? "reality-row" : ""}>
                      <td className="mono">
                        {r.is_reality ? (
                          <span className="badge accent">REALITY</span>
                        ) : (
                          <strong>#{r.rank}</strong>
                        )}
                      </td>

                      <td>
                        <div style={{ display: "flex", alignItems: "center", gap: 6, flexWrap: "wrap" }}>
                          <span className={`badge ${r.is_reality ? "accent" : "cyan"}`}>{r.harness}</span>
                          <strong className="mono">{r.model}</strong>
                          {r.effort && <span className="badge">{r.effort}</span>}
                        </div>
                        <div className="muted">
                          {r.user} · {r.runs_count} {r.runs_count === 1 ? "run" : "runs"}
                          {!r.is_reality && r.avg_wall_s > 0 ? ` · ${formatTime(r.avg_wall_s)}` : ""}
                        </div>
                      </td>

                      <td className="score-cell">
                        <div className="score-main">
                          <span className="score-num" style={r.is_reality ? { color: "var(--accent)" } : undefined}>
                            {score.toLocaleString()}
                          </span>
                          <span className="score-max">/ 10,000</span>
                        </div>
                        <div className="score-bar" title={`Human ${sHuman}/6000 · Gate ${sGate}/2500 · FPS ${sPerf}/1500`}>
                          <div className="seg-human" style={{ width: `${(sHuman / 10000) * 100}%` }} />
                          <div className="seg-gate" style={{ width: `${(sGate / 10000) * 100}%` }} />
                          <div className="seg-perf" style={{ width: `${(sPerf / 10000) * 100}%` }} />
                        </div>
                        <div className="score-sub">
                          <span style={{ color: "var(--accent)" }}>H {sHuman.toLocaleString()}</span>
                          <span style={{ color: "var(--good)" }}>G {sGate.toLocaleString()}</span>
                          <span style={{ color: "var(--cyan)" }}>F {sPerf.toLocaleString()}</span>
                        </div>
                        {isMultiScene && !r.is_reality && scDone > 0 && scDone < scTotal && (
                          <div className="muted" style={{ marginTop: 2 }}>
                            avg {(r.avg_scene_score ?? 0).toLocaleString()} on {scDone} done
                          </div>
                        )}
                      </td>

                      {isMultiScene && (
                        <td className="coverage-cell">
                          <div className="coverage-head">
                            <span className={`badge ${r.is_reality ? "accent" : isComplete ? "good" : ""}`}>
                              {scDone}/{scTotal} {isComplete ? "✓" : "partial"}
                            </span>
                          </div>
                          <div className="scene-chips">
                            {(r.scene_scores || []).map((sc) => {
                              const cls = r.is_reality
                                ? "reality"
                                : !sc.completed
                                  ? "missing"
                                  : sc.passed
                                    ? "done"
                                    : "fail";
                              const tip = r.is_reality
                                ? `${sc.label} (${sc.id}): Ground Truth 10,000 / 10,000`
                                : sc.completed
                                  ? `${sc.label} (${sc.id}): ${sc.score.toLocaleString()}/10,000 · ${sc.passed ? "PASS" : "FAIL"}${sc.avg_fps ? ` · ${sc.avg_fps.toFixed(1)} FPS` : ""}${sc.runs > 1 ? ` · best of ${sc.runs} runs` : ""} (click to inspect)`
                                  : `${sc.label} (${sc.id}): not run yet (0 pts toward Suite Index · click to view scene)`;
                              return (
                                <button
                                  key={sc.id}
                                  type="button"
                                  className={`scene-chip ${cls}`}
                                  title={tip}
                                  onClick={() => {
                                    if (r.is_reality) return;
                                    if (sc.completed && sc.run_id) {
                                      onOpenRun(sc.run_id);
                                    } else {
                                      setTask(sc.id);
                                      setTier("");
                                    }
                                  }}
                                >
                                  <span>{sc.label}</span>
                                  {sc.completed && !r.is_reality && (
                                    <span className="scene-chip-pts">
                                      {sc.passed ? (sc.score >= 1000 ? `${(sc.score / 1000).toFixed(1)}k` : sc.score) : "✗"}
                                    </span>
                                  )}
                                </button>
                              );
                            })}
                          </div>
                        </td>
                      )}

                      <td className="mono">
                        {r.is_reality ? (
                          <span className="badge accent">Ground Truth Ceiling</span>
                        ) : r.reality_votes > 0 ? (
                          <div>
                            <strong>{foolRate.toFixed(1)}%</strong>{" "}
                            <span className="muted">fooled (n={r.reality_votes})</span>
                            <div className="muted">
                              95% CI {foolLo.toFixed(0)}–{foolHi.toFixed(0)}%
                              {r.votes > 0 ? ` · Elo ${r.rating.toFixed(0)}` : ""}
                              {r.top_giveaway_cue ? ` · tell: ${r.top_giveaway_cue}` : ""}
                            </div>
                          </div>
                        ) : r.votes > 0 ? (
                          <div>
                            <strong>Elo {r.rating.toFixed(0)}</strong>
                            <div className="muted">
                              {r.wins}W-{r.losses}L-{r.ties}T
                            </div>
                          </div>
                        ) : (
                          <span className="muted">Not judged yet</span>
                        )}
                      </td>

                      <td className="mono">
                        <div style={{ display: "flex", gap: 6, flexWrap: "wrap", alignItems: "center" }}>
                          <span className={`badge ${r.pass_rate >= 100 ? "good" : r.pass_rate > 0 ? "accent" : "bad"}`}>
                            Gate {r.pass_rate.toFixed(0)}%
                          </span>
                          {r.is_reality ? (
                            <span className="badge good">Camera</span>
                          ) : r.avg_fps ? (
                            <span className={`badge ${r.is_realtime ? "good" : ""}`}>
                              {r.is_realtime ? "RT ✓" : "Offline"} · {r.avg_fps.toFixed(1)} FPS
                            </span>
                          ) : null}
                        </div>
                        {!r.is_reality && r.p95_frame_ms ? (
                          <div className="muted" style={{ marginTop: 3 }}>
                            p95 {r.p95_frame_ms.toFixed(1)} ms
                          </div>
                        ) : null}
                      </td>

                      <td>
                        {!r.is_reality && r.latest_run_id && (
                          <button className="btn" onClick={() => onOpenRun(r.latest_run_id)}>
                            Inspect
                          </button>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </div>
    </div>
  );
}
