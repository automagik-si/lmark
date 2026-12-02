export interface TaskItem {
  id: string;
  title: string;
  kind: string;
  summary: string;
  runs: number;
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
  user: string;
  harness: string;
  harness_version?: string;
  model: string;
  effort?: string;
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

export interface EvalReport {
  run_id: string;
  task: string;
  evaluated_at: string;
  passed: boolean;
  failure_reason?: string;
  install_exit: number;
  build_exit: number;
  build_s: number;
  test_exit: number;
  tests_passed: number;
  tests_failed: number;
  http_status: number;
  console_errors: string[];
  page_errors: string[];
  non_blank_ratio: number;
  desktop_overflow_px: number;
  mobile_overflow_px: number;
  transfer_kib: number;
  avg_fps?: number;
  p95_frame_ms?: number;
  step_mode_ok?: boolean | null;
  video_file?: string;
  screenshots?: string[];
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

export interface RunBundle {
  meta: RunMeta;
  eval?: EvalReport | null;
  judge?: JudgeReport | null;
}

export interface LeaderboardRow {
  rank: number;
  rank_best: number;
  rank_worst: number;
  system_key: string;
  task: string;
  user: string;
  harness: string;
  harness_version?: string;
  model: string;
  effort?: string;
  rating: number;
  ci_half_width: number;
  votes: number;
  wins: number;
  losses: number;
  ties: number;
  both_bad: number;
  runs_count: number;
  pass_rate: number;
  avg_wall_s: number;
  avg_fps?: number;
  avg_judge_score?: number;
  latest_run_id: string;
  has_video: boolean;
}

export interface LeaderboardResponse {
  task: string;
  total_runs: number;
  total_votes: number;
  rows: LeaderboardRow[];
}

export interface ArenaPairResponse {
  available: boolean;
  reason?: string;
  pair_id?: string;
  task?: string;
  side_a?: { video_url: string };
  side_b?: { video_url: string };
}

export interface ArenaVoteResponse {
  recorded: boolean;
  vote_id: string;
  outcome: string;
  reveal_a: RunBundle;
  reveal_b: RunBundle;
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
