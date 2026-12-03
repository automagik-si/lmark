export interface TaskItem {
  id: string;
  title: string;
  kind: string;
  tier?: string;
  suite_version?: string;
  duration_s?: number;
  fps?: number;
  summary: string;
  runs: number;
  real_takes: number;
}

export interface HardwareInfo {
  os: string;
  arch: string;
  cpu?: string;
  ram_gib?: number;
  gpu?: string;
  gpu_vram?: string;
}

export interface RunMeta {
  id: string;
  task: string;
  suite_version?: string;
  task_version?: string;
  protocol_version?: string;
  user: string;
  harness: string;
  harness_version?: string;
  model: string;
  effort?: string;
  trial_index?: number;
  command?: string;
  started_at: string;
  ended_at: string;
  wall_s: number;
  exit_code: number;
  files_changed: number;
  source_loc: number;
  commits: number;
  hardware: HardwareInfo;
  submitted_url?: string;
}

export interface FPSWindow {
  start_s: number;
  end_s: number;
  avg_fps: number;
  p95_frame_ms: number;
  delivered_frames: number;
  stalls: number;
  sim_s_per_wall_s: number;
}

export interface BriefItemResult {
  id: string;
  present: boolean;
}

export interface TemporalSpike {
  frame: number;
  time_s: number;
  tile_mae: number;
}

export interface EvalReport {
  run_id: string;
  task: string;
  suite_version?: string;
  protocol_version?: string;
  evaluated_at: string;
  passed: boolean;
  failure_reason?: string;
  build_sha256?: string;
  eval_seed?: number;
  three_version?: string;

  install_exit: number;
  build_exit: number;
  build_s: number;
  test_exit: number;
  tests_passed: number;
  tests_failed: number;
  http_status: number;

  zero_asset_ok?: boolean | null;
  zero_asset_violations?: string[];
  dep_violations?: string[];
  import_violations?: string[];
  runtime_hook_hits?: string[];
  disallowed_requests?: string[];
  literal_opaque_bytes?: number;
  literal_array_elements?: number;
  first_party_source_bytes?: number;

  console_errors: string[];
  page_errors: string[];
  non_blank_ratio: number;
  desktop_overflow_px: number;
  mobile_overflow_px: number;
  transfer_kib: number;

  rail_ok?: boolean | null;
  determinism_ok?: boolean | null;
  reload_ok?: boolean | null;
  seed_sensitive_ok?: boolean | null;
  parity_ok?: boolean | null;
  counterfactual_ok?: boolean | null;
  motion_ok?: boolean | null;
  offrail_ok?: boolean | null;
  parallax_flag?: boolean;
  max_tile_error?: number;
  step_mode_ok?: boolean | null;

  gpu_adapter?: string;
  renderer?: string;
  software_gl?: boolean;
  avg_fps?: number;
  p95_frame_ms?: number;
  fps_windows?: FPSWindow[];
  realtime?: boolean | null;
  seek_step_ms_p95?: number;

  brief_coverage?: number | null;
  brief_items?: BriefItemResult[];
  temporal_spikes?: TemporalSpike[];

  video_file?: string;
  segment_videos?: string[];
  screenshots?: string[];
  checkpoint_shots?: string[];
  offrail_shots?: string[];
}

export interface CriterionScore {
  id: string;
  score: number;
  weight?: number;
  notes: string;
  evidence?: string[];
}

export interface JudgeReport {
  run_id: string;
  judge_harness: string;
  judge_model: string;
  judged_at: string;
  overall: number;
  summary: string;
  strengths?: string[];
  issues?: string[];
  criteria: CriterionScore[];
}

export interface RunScoreSummary {
  total: number;
  human: number;
  gate: number;
  perf: number;
  fooling_rate: number;
  fooling_ci_low: number;
  fooling_ci_high: number;
  reality_votes: number;
}

export interface RunBundle {
  meta: RunMeta;
  eval?: EvalReport | null;
  judge?: JudgeReport | null;
  score?: RunScoreSummary | null;
}

export interface RealTake {
  id: string;
  suite_version: string;
  task: string;
  segment?: string;
  video_file: string;
  camera_info?: string;
  license?: string;
}

export interface RealityNextResponse {
  available: boolean;
  all_done?: boolean;
  reason?: string;
  challenge_id?: string;
  suite_version?: string;
  task?: string;
  task_title?: string;
  segment?: string;
  duration_s?: number;
  video_url?: string;
  has_real_takes?: boolean;
  total_clips?: number;
  judged_by_voter?: number;
  remaining?: number;
}

export interface RealityVoteResponse {
  recorded: boolean;
  vote_id: string;
  guess: "real" | "ai";
  is_real: boolean;
  correct: boolean;
  clip_id: string;
  run?: RunBundle | null;
  real_take?: RealTake | null;
}

export interface SceneScore {
  id: string;
  label: string;
  tier?: string;
  completed: boolean;
  score: number;
  score_human: number;
  score_gate: number;
  score_perf: number;
  passed: boolean;
  avg_fps?: number;
  realtime: boolean;
  runs: number;
  run_id?: string;
}

export interface LeaderboardRow {
  rank: number;
  rank_best: number;
  rank_worst: number;
  is_reality?: boolean;
  system_key: string;
  suite_version?: string;
  task: string;
  user: string;
  harness: string;
  harness_version?: string;
  model: string;
  effort?: string;

  score: number;
  score_human: number;
  score_gate: number;
  score_perf: number;

  scenes_completed: number;
  scenes_total: number;
  avg_scene_score: number;
  scene_scores?: SceneScore[];

  fooling_rate: number;
  fooling_ci_low: number;
  fooling_ci_high: number;
  reality_votes: number;
  vs_reality_win_rate: number;
  vs_reality_ci_low: number;
  vs_reality_ci_high: number;
  vs_reality_votes: number;
  top_giveaway_cue?: string;

  rating: number;
  ci_half_width: number;
  votes: number;
  wins: number;
  losses: number;
  ties: number;
  both_bad: number;

  runs_count: number;
  pass_rate: number;
  zero_asset_rate: number;
  counterfactual_rate?: number;
  avg_wall_s: number;

  avg_fps?: number;
  p95_frame_ms?: number;
  is_realtime: boolean;
  avg_judge_score?: number;
  latest_run_id: string;
  has_video: boolean;
}

export interface LeaderboardResponse {
  active_suite: string;
  suite_versions: string[];
  task: string;
  mode?: "suite_index" | "tier_index" | "single_scene";
  scenes_total?: number;
  has_real_takes: boolean;
  total_runs: number;
  total_votes: number;
  total_reality_votes: number;
  rows: LeaderboardRow[];
}

export interface ArenaPairResponse {
  available: boolean;
  all_done?: boolean;
  reason?: string;
  pair_id?: string;
  suite_version?: string;
  task?: string;
  segment?: string;
  side_a?: { video_url: string };
  side_b?: { video_url: string };
  total_pairs?: number;
  judged_by_voter?: number;
  remaining?: number;
}

export interface ArenaVoteResponse {
  recorded: boolean;
  vote_id: string;
  outcome: string;
  is_real_a: boolean;
  is_real_b: boolean;
  reveal_a?: RunBundle | null;
  reveal_b?: RunBundle | null;
  real_take_a?: RealTake | null;
  real_take_b?: RealTake | null;
}

export function formatTime(sec: number): string {
  if (!Number.isFinite(sec) || sec <= 0) return "—";
  if (sec < 60) return `${sec.toFixed(1)}s`;
  const m = Math.floor(sec / 60);
  const s = Math.round(sec % 60);
  if (m < 60) return `${m}m ${s}s`;
  const h = Math.floor(m / 60);
  return `${h}h ${m % 60}m`;
}
