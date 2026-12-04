import { useEffect, useState } from "react";
import { AnalyticsCharts } from "../components/AnalyticsCharts";
import type { LeaderboardResponse, TaskItem } from "../types";
import {
  formatMinutes,
  formatUSD,
  formatWh,
  providerColor,
} from "../types";

interface Props {
  onOpenRun: (id: string) => void;
  onOpenArena: (task: string) => void;
  onOpenEval: () => void;
}

type ViewMode = "both" | "charts" | "table";
type DeployFilter = "" | "cloud" | "local";

export function Leaderboard({ onOpenRun, onOpenArena, onOpenEval }: Props) {
  const [tasks, setTasks] = useState<TaskItem[]>([]);
  const [suite, setSuite] = useState("1.0");
  const [tier, setTier] = useState("");
  const [task, setTask] = useState("");
  const [realtimeOnly, setRealtimeOnly] = useState(false);
  const [completeOnly, setCompleteOnly] = useState(false);
  const [deploy, setDeploy] = useState<DeployFilter>("");
  const [harness, setHarness] = useState("");
  const [search, setSearch] = useState("");
  const [viewMode, setViewMode] = useState<ViewMode>("both");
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
    if (deploy) params.set("deployment", deploy);
    if (realtimeOnly) params.set("realtime", "1");
    if (completeOnly && task === "") params.set("complete", "1");
    fetch(`/api/v1/leaderboard?${params.toString()}`)
      .then((r) => r.json())
      .then((d: LeaderboardResponse) => setData(d))
      .catch(() => setData(null))
      .finally(() => setLoading(false));
  }, [suite, tier, task, harness, deploy, realtimeOnly, completeOnly]);

  const rows = (data?.rows || []).filter((r) => {
    if (!search.trim()) return true;
    const q = search.toLowerCase();
    return (
      r.user.toLowerCase().includes(q) ||
      r.model.toLowerCase().includes(q) ||
      r.harness.toLowerCase().includes(q) ||
      (r.provider || "").toLowerCase().includes(q) ||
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
          <h1>Realism-Bench Leaderboard &amp; Analytics</h1>
          {isMultiScene ? (
            <p className="subtitle">
              {tier === "anchored" ? (
                <>
                  <strong>Tier R Index (0–10,000)</strong>: equal-weight across <strong>3 anchored scenes</strong> (R1–R3 · unrun = 0). Compare quality, task time, cloud cost &amp; local energy.
                </>
              ) : tier === "cinema" ? (
                <>
                  <strong>Tier C Index (0–10,000)</strong>: equal-weight across <strong>2 cinema scenes</strong> (C1–C2 · unrun = 0). Compare quality, task time, cloud cost &amp; local energy.
                </>
              ) : (
                <>
                  <strong>Suite v1.0 Index (0–10,000)</strong>: equal-weight across <strong>5 scenes</strong> (20% each · unrun = 0) — Visual Craft (3,000) · Fooled-Me Turing (3,000) · Gate (2,500) · FPS (1,500).
                </>
              )}
            </p>
          ) : (
            <p className="subtitle">
              <strong>Head-to-Head on {task} (0–10,000)</strong>: Visual Craft (3,000) · Fooled-Me Turing (3,000) · Gate (2,500) · Real-Time FPS (1,500).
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
          <button className="btn" onClick={onOpenEval}>
            Rate Clips (1–5)
          </button>
          <button className="btn primary" onClick={() => onOpenArena(task)}>
            A/B Compare →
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
        <div className="aa-mini-tabs">
          <button type="button" className={`aa-mini-tab ${viewMode === "both" ? "active" : ""}`} onClick={() => setViewMode("both")}>
            Charts + Table
          </button>
          <button type="button" className={`aa-mini-tab ${viewMode === "charts" ? "active" : ""}`} onClick={() => setViewMode("charts")}>
            Charts
          </button>
          <button type="button" className={`aa-mini-tab ${viewMode === "table" ? "active" : ""}`} onClick={() => setViewMode("table")}>
            Table
          </button>
        </div>

        <div className="aa-mini-tabs">
          <button type="button" className={`aa-mini-tab ${deploy === "" ? "active" : ""}`} onClick={() => setDeploy("")}>
            All Models
          </button>
          <button type="button" className={`aa-mini-tab ${deploy === "cloud" ? "active" : ""}`} onClick={() => setDeploy("cloud")}>
            Cloud
          </button>
          <button type="button" className={`aa-mini-tab ${deploy === "local" ? "active" : ""}`} onClick={() => setDeploy("local")}>
            Local ⚡
          </button>
        </div>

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
          placeholder="Search model, provider, harness…"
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
          <span>Real-Time Only (≥ 30 FPS)</span>
        </button>

        {isMultiScene && (
          <button
            className={`toggle-pill ${completeOnly ? "active" : ""}`}
            onClick={() => setCompleteOnly((v) => !v)}
          >
            <span>{completeOnly ? "✓" : "○"}</span>
            <span>Complete ({scenesDenom}/{scenesDenom})</span>
          </button>
        )}
      </div>

      {/* Artificial Analysis–style Bar Strip + Pareto Frontier */}
      {!loading && rows.length > 0 && viewMode !== "table" && (
        <AnalyticsCharts rows={rows} isMultiScene={isMultiScene} onOpenRun={onOpenRun} />
      )}

      {/* Full Leaderboard Table */}
      {viewMode !== "charts" && (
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
              <code>{completeOnly ? "npx realism-bench run all" : "npx realism-bench"}</code>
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
                    <th>Visual Craft</th>
                    <th>Fooled %</th>
                    <th>Time · Cost / Energy</th>
                    <th>Tech (Gate · FPS)</th>
                    <th></th>
                  </tr>
                </thead>
                <tbody>
                  {rows.map((r) => {
                    const score = r.score ?? 0;
                    const sHuman = r.score_human ?? 0;
                    const sCraft = r.score_craft ?? 0;
                    const sTuring = r.score_turing ?? 0;
                    const sGate = r.score_gate ?? 0;
                    const sPerf = r.score_perf ?? 0;
                    const foolRate = r.fooling_rate ?? 0;
                    const foolN = r.fooling_total ?? r.reality_votes ?? 0;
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
                            <span
                              className="aa-dot"
                              style={{ background: providerColor(r.provider) }}
                              title={r.provider || "Other"}
                            />
                            <span className={`badge ${r.is_reality ? "accent" : "cyan"}`}>{r.harness}</span>
                            <strong className="mono">{r.model}</strong>
                            {r.effort && <span className="badge">{r.effort}</span>}
                            {r.is_local && <span className="badge good">LOCAL ⚡</span>}
                          </div>
                          <div className="muted">
                            {r.provider || "Other"} · {r.user} · {r.runs_count} {r.runs_count === 1 ? "run" : "runs"}
                          </div>
                        </td>

                        <td className="score-cell">
                          <div className="score-main">
                            <span className="score-num" style={r.is_reality ? { color: "var(--accent)" } : undefined}>
                              {score.toLocaleString()}
                            </span>
                            <span className="score-max">/ 10,000</span>
                          </div>
                          <div
                            className="score-bar"
                            title={`Craft ${sCraft}/3000 · Turing ${sTuring}/3000 · Gate ${sGate}/2500 · FPS ${sPerf}/1500`}
                          >
                            <div className="seg-human" style={{ width: `${(sHuman / 10000) * 100}%` }} />
                            <div className="seg-gate" style={{ width: `${(sGate / 10000) * 100}%` }} />
                            <div className="seg-perf" style={{ width: `${(sPerf / 10000) * 100}%` }} />
                          </div>
                          <div className="score-sub">
                            <span style={{ color: "var(--accent)" }} title="Visual Craft + Fooled Turing">
                              H {sHuman.toLocaleString()}
                            </span>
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
                                    ? `${sc.label} (${sc.id}): ${sc.score.toLocaleString()}/10,000 · ${sc.passed ? "PASS" : "FAIL"}${sc.wall_s ? ` · ${formatMinutes(sc.wall_s)}` : ""}${sc.avg_fps ? ` · ${sc.avg_fps.toFixed(1)} FPS` : ""}${sc.runs > 1 ? ` · best of ${sc.runs} runs` : ""} (click to inspect)`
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
                            <span className="badge accent">5.0 / 5 Ceiling</span>
                          ) : (r.tier_votes ?? 0) > 0 || r.votes > 0 ? (
                            <div>
                              {(r.tier_votes ?? 0) > 0 && (
                                <div>
                                  <strong>{(r.avg_realism_tier ?? 0).toFixed(2)}</strong>
                                  <span className="muted"> / 5 (n={r.tier_votes})</span>
                                </div>
                              )}
                              {r.votes > 0 && (
                                <div className="muted">
                                  Elo <strong style={{ color: "var(--text)" }}>{r.rating.toFixed(0)}</strong> · {r.wins}W-{r.losses}L{r.ties > 0 ? `-${r.ties}T` : ""}
                                </div>
                              )}
                            </div>
                          ) : (
                            <span className="muted">Not rated yet</span>
                          )}
                        </td>

                        <td className="mono">
                          {r.is_reality ? (
                            <span className="badge accent">Real Camera</span>
                          ) : foolN > 0 ? (
                            <div>
                              <strong style={{ color: foolRate > 0 ? "var(--accent)" : "var(--text)" }}>
                                {foolRate.toFixed(1)}%
                              </strong>
                              <div className="muted">
                                {r.fooled_count ?? 0}/{foolN} checks
                                {r.top_giveaway_cue ? ` · ${r.top_giveaway_cue}` : ""}
                              </div>
                            </div>
                          ) : (
                            <span className="muted">0% (n=0)</span>
                          )}
                        </td>

                        <td className="mono">
                          {r.is_reality ? (
                            <span className="muted">—</span>
                          ) : (
                            <div>
                              <div>
                                <strong>{formatMinutes(r.avg_wall_s)}</strong>
                                <span className="muted"> / task</span>
                              </div>
                              <div className="muted">
                                {r.has_energy ? (
                                  <>
                                    ⚡ {formatWh(r.avg_energy_wh)}
                                    {r.avg_watts ? ` · ${r.avg_watts.toFixed(0)}W` : ""}
                                    {r.electricity_usd ? ` (${formatUSD(r.electricity_usd)})` : ""}
                                  </>
                                ) : r.has_cost ? (
                                  <>
                                    {formatUSD(r.avg_cost_usd)}
                                    {r.cost_source ? ` · ${r.cost_source === "pricing_table" ? "est" : r.cost_source}` : ""}
                                  </>
                                ) : (
                                  <span>cost/Wh: —</span>
                                )}
                              </div>
                            </div>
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
      )}
    </div>
  );
}
