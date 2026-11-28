# 00-smoke: runner fixture task

A tiny task for testing the runner, not a benchmark task: no hidden set, no score. The agent creates one file,
`hello.txt` containing `hi`, so a run uses a handful of model requests. The watchdog test (SIGSTOP, short stall
window) and the normal `done` run of lmark 0.1 run on it, never on 01-viewer.

    lmark go --task 00-smoke --system omp-19.2.1_inkling-2-mini_nvfp4_think-medium

`task.json` and `environment.lock.json` are written by `lmark task-manifest --task 00-smoke`.
