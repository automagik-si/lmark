import { useEffect, useState } from "react";
import { AnalyticsCharts } from "../components/AnalyticsCharts";
import type { LeaderboardResponse, TaskItem } from "../types";
import {
  buildAgentCopyText,
  formatMinutes,
  formatUSD,
  formatWh,
  friendlyModelName,
  providerColor,
  sceneFriendlyName,
  sceneFriendlyShort,
} from "../types";

interface Props {
  onOpenRun: (id: string) => void;
  onOpenArena: (task: string) => void;
}

export function Leaderboard({ onOpenRun, onOpenArena }: Props) {
  const [tasks, setTasks] = useState<TaskItem[]>([]);
  const [suite, setSuite] = useState("1.0");
  const [task, setTask] = useState("");
  const [completeOnly, setCompleteOnly] = useState(false);
  const [search, setSearch] = useState("");
  const [data, setData] = useState<LeaderboardResponse | null>(null);
  const [loading, setLoading] = useState(true);
  const [copiedKey, setCopiedKey] = useState("");

  function copyRecipeForAgent(key: string, text: string) {
    if (navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).catch(() => {});
    }
    setCopiedKey(key);
    window.setTimeout(() => {
      setCopiedKey((cur) => (cur === key ? "" : cur));
    }, 2000);
  }

  useEffect(() => {
    fetch("/api/v1/tasks")
      .then((r) => r.json())
      .then((d) => setTasks(d.tasks || []))
      .catch(() => {});
  }, []);

  useEffect(() => {
    setLoading(true);
    const params = new URLSearchParams();
    params.set("suite", suite);
    if (task) params.set("task", task);
    if (completeOnly && task === "") params.set("complete", "1");
    fetch(`/api/v1/leaderboard?${params.toString()}`)
      .then((r) => r.json())
      .then((d: LeaderboardResponse) => setData(d))
      .catch(() => setData(null))
      .finally(() => setLoading(false));
  }, [suite, task, completeOnly]);

  const hasV2 = (data?.suite_versions || []).includes("2.0");
  const isV2 = suite === "2.0";

  const rows = (data?.rows || []).filter((r) => {
    if (!search.trim()) return true;
    const q = search.toLowerCase();
    return (
      friendlyModelName(r.model, r.effort).toLowerCase().includes(q) ||
      r.model.toLowerCase().includes(q) ||
      (r.provider || "").toLowerCase().includes(q) ||
      (r.recipe?.badge || "").toLowerCase().includes(q) ||
      (r.recipe?.engine || "").toLowerCase().includes(q) ||
      (r.recipe?.hardware_gpus || "").toLowerCase().includes(q)
    );
  });

  const isMultiScene = task === "";
  const scenesDenom = data?.scenes_total ?? 5;
  const hasAnyRecipe = rows.some((r) => Boolean(r.recipe));

  return (
    <div>
      <div className="header-row">
        <div>
          <h1>Can AI Code Look Like Real Video?</h1>
          <p className="subtitle">
            Each AI writes a live 3D video scene from pure math and code — no photos, no downloads, no shortcuts. Scored out of 10,000 by real people and smooth playback.
          </p>
        </div>
        <button className="btn primary" onClick={() => onOpenArena(task)}>
          Compare Two Videos →
        </button>
      </div>

      <div className="filters">
        {hasV2 && (
          <div style={{ display: "inline-flex", gap: 6 }}>
            <button
              type="button"
              className={`toggle-pill ${suite === "1.0" ? "active" : ""}`}
              onClick={() => setSuite("1.0")}
            >
              v1.0 Standard
            </button>
            <button
              type="button"
              className={`toggle-pill ${suite === "2.0" ? "active" : ""}`}
              onClick={() => setSuite("2.0")}
            >
              v2.0 Parallel
            </button>
          </div>
        )}

        <select className="select" value={task} onChange={(e) => setTask(e.target.value)}>
          <option value="">All 5 Scenes (Overall)</option>
          {tasks
            .filter((t) => t.kind === "scene")
            .map((t) => (
              <option key={t.id} value={t.id}>
                {sceneFriendlyName(t.id)}
              </option>
            ))}
        </select>

        <input
          className="input"
          placeholder="Search AI model…"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
        />

        {isMultiScene && (
          <button
            className={`toggle-pill ${completeOnly ? "active" : ""}`}
            onClick={() => setCompleteOnly((v) => !v)}
          >
            <span>{completeOnly ? "✓" : "○"}</span>
            <span>Finished All 5 Scenes</span>
          </button>
        )}
      </div>

      {!loading && rows.length > 0 && (
        <AnalyticsCharts rows={rows} isMultiScene={isMultiScene} onOpenRun={onOpenRun} />
      )}

      <div className="card">
        {loading ? (
          <div className="empty-state">Loading rankings…</div>
        ) : rows.length === 0 ? (
          <div className="empty-state">
            <div>No AI models match this filter yet.</div>
          </div>
        ) : (
          <div className="table-wrap">
            <table>
              <thead>
                <tr>
                  <th>#</th>
                  <th>AI Model</th>
                  {hasAnyRecipe && <th>Recipe</th>}
                  <th>Score</th>
                  {isMultiScene && <th>Scenes</th>}
                  <th>Human Rating</th>
                  <th>Looked Real</th>
                  <th>Time · Cost</th>
                  {isV2 && <th>Teamwork</th>}
                  <th>Smoothness</th>
                  <th></th>
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => {
                  const score = r.score ?? 0;
                  const sHuman = r.score_human ?? 0;
                  const sGate = r.score_gate ?? 0;
                  const sPerf = r.score_perf ?? 0;
                  const sSpeedOrch = (r.score_speed ?? 0) + (r.score_orch ?? 0);
                  const foolRate = r.fooling_rate ?? 0;
                  const foolN = r.fooling_total ?? r.reality_votes ?? 0;
                  const scDone = r.scenes_completed ?? 0;
                  const scTotal = r.scenes_total ?? scenesDenom;

                  return (
                    <tr key={`${r.system_key}:${r.task}`} className={r.is_reality ? "reality-row" : ""}>
                      <td className="mono">
                        {r.is_reality ? (
                          <span className="badge accent">REAL</span>
                        ) : (
                          <strong>#{r.rank}</strong>
                        )}
                      </td>

                      <td>
                        <div style={{ display: "flex", alignItems: "center", gap: 8, flexWrap: "wrap" }}>
                          <span
                            className="aa-dot"
                            style={{ background: providerColor(r.provider) }}
                            title={r.provider || "AI"}
                          />
                          <strong>
                            {r.is_reality ? "Real Camera Video" : friendlyModelName(r.model, r.effort)}
                          </strong>
                          {r.is_local && <span className="badge good">Local</span>}
                        </div>
                        <div className="muted">
                          {r.is_reality ? "Ground truth" : r.provider || "AI"}
                        </div>
                      </td>

                      {hasAnyRecipe && (
                        <td className="recipe-cell">
                          {r.recipe ? (
                            <div>
                              <div className="recipe-badge-line" title={r.recipe.id}>
                                {r.recipe.badge || r.recipe.engine || r.recipe.id}
                              </div>
                              {r.recipe.hardware_gpus && (
                                <div className="muted" style={{ fontSize: 11.5 }}>
                                  {r.recipe.hardware_gpus}
                                </div>
                              )}
                              <div className="recipe-actions">
                                <button
                                  type="button"
                                  className="recipe-mini-btn"
                                  onClick={() => copyRecipeForAgent(r.system_key, buildAgentCopyText(r.recipe!))}
                                  title="Copy reproducible setup prompt for your coding agent"
                                >
                                  {copiedKey === r.system_key ? "✓ Copied" : "Copy for Agent"}
                                </button>
                                {r.recipe.recipe_card_url && (
                                  <a
                                    className="recipe-mini-link"
                                    href={r.recipe.recipe_card_url}
                                    target="_blank"
                                    rel="noreferrer"
                                  >
                                    Card ↗
                                  </a>
                                )}
                              </div>
                            </div>
                          ) : (
                            <span className="muted">—</span>
                          )}
                        </td>
                      )}

                      <td className="score-cell">
                        <div className="score-main">
                          <span className="score-num" style={r.is_reality ? { color: "var(--accent)" } : undefined}>
                            {score.toLocaleString()}
                          </span>
                          <span className="score-max">/ 10,000</span>
                        </div>
                        <div className="score-bar" title={isV2 ? "Human score · Verified rules · Smooth video · Speed & teamwork" : "Human score · Verified rules · Smooth video"}>
                          <div className="seg-human" style={{ width: `${(sHuman / 10000) * 100}%` }} />
                          <div className="seg-gate" style={{ width: `${(sGate / 10000) * 100}%` }} />
                          <div className="seg-perf" style={{ width: `${(sPerf / 10000) * 100}%` }} />
                          {sSpeedOrch > 0 && (
                            <div className="seg-speed" style={{ width: `${(sSpeedOrch / 10000) * 100}%` }} />
                          )}
                        </div>
                      </td>

                      {isMultiScene && (
                        <td className="coverage-cell">
                          <div className="scene-chips">
                            {(r.scene_scores || []).map((sc) => {
                              const cls = r.is_reality
                                ? "reality"
                                : !sc.completed
                                  ? "missing"
                                  : sc.passed
                                    ? "done"
                                    : "fail";
                              return (
                                <button
                                  key={sc.id}
                                  type="button"
                                  className={`scene-chip ${cls}`}
                                  title={
                                    sc.completed
                                      ? `Watch ${sceneFriendlyName(sc.id)} (${sc.score.toLocaleString()} pts)`
                                      : `${sceneFriendlyName(sc.id)} — not tested yet`
                                  }
                                  onClick={() => {
                                    if (r.is_reality) return;
                                    if (sc.completed && sc.run_id) {
                                      onOpenRun(sc.run_id);
                                    } else {
                                      setTask(sc.id);
                                    }
                                  }}
                                >
                                  <span>{sceneFriendlyShort(sc.id, sc.label)}</span>
                                </button>
                              );
                            })}
                          </div>
                          {!r.is_reality && scDone < scTotal && (
                            <div className="muted" style={{ marginTop: 4 }}>
                              {scDone} of {scTotal} scenes
                            </div>
                          )}
                        </td>
                      )}

                      <td>
                        {r.is_reality ? (
                          <span className="badge accent">5.0 / 5</span>
                        ) : (r.tier_votes ?? 0) > 0 ? (
                          <div>
                            <strong>{(r.avg_realism_tier ?? 0).toFixed(1)} / 5</strong>
                            <div className="muted">
                              {r.votes > 0 ? `${r.wins}W–${r.losses}L head-to-head` : `${r.tier_votes} ratings`}
                            </div>
                          </div>
                        ) : r.votes > 0 ? (
                          <div>
                            <strong>{r.wins}W–{r.losses}L</strong>
                            <div className="muted">head-to-head</div>
                          </div>
                        ) : (
                          <span className="muted">Not rated yet</span>
                        )}
                      </td>

                      <td>
                        {r.is_reality ? (
                          <span className="badge accent">Real</span>
                        ) : foolN > 0 ? (
                          <div>
                            <strong style={{ color: foolRate > 0 ? "var(--accent)" : "var(--text)" }}>
                              {foolRate.toFixed(0)}%
                            </strong>
                            <div className="muted">
                              {r.fooled_count ?? 0} of {foolN}
                            </div>
                          </div>
                        ) : (
                          <span className="muted">0%</span>
                        )}
                      </td>

                      <td>
                        {r.is_reality ? (
                          <span className="muted">—</span>
                        ) : (
                          <div>
                            <div>
                              <strong>{formatMinutes(r.avg_wall_s)}</strong>
                            </div>
                            <div className="muted">
                              {r.has_energy
                                ? `⚡ ${formatWh(r.avg_energy_wh)}`
                                : r.has_cost
                                  ? formatUSD(r.avg_cost_usd)
                                  : "—"}
                            </div>
                          </div>
                        )}
                      </td>

                      {isV2 && (
                        <td>
                          {r.is_reality ? (
                            <span className="muted">—</span>
                          ) : (r.max_parallel_subagents ?? 0) > 0 ? (
                            <div>
                              <strong>{r.max_parallel_subagents} parallel helpers</strong>
                              <div className="muted">
                                {r.parallel_speedup && r.parallel_speedup > 1.15
                                  ? `${r.parallel_speedup.toFixed(1)}× suite speedup`
                                  : r.avg_modular_files
                                    ? `${Math.round(r.avg_modular_files)} modules`
                                    : "modular"}
                              </div>
                            </div>
                          ) : (
                            <span className="muted">Single agent</span>
                          )}
                        </td>
                      )}

                      <td>
                        {r.is_reality ? (
                          <span className="badge good">Smooth</span>
                        ) : r.avg_fps ? (
                          <span className={`badge ${r.is_realtime ? "good" : ""}`}>
                            {Math.round(r.avg_fps)} fps
                          </span>
                        ) : (
                          <span className="muted">—</span>
                        )}
                      </td>

                      <td>
                        {!r.is_reality && r.latest_run_id && (
                          <button className="btn" onClick={() => onOpenRun(r.latest_run_id)}>
                            Watch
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
