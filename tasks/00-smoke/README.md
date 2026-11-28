# Task 00: smoke

A fixture task for the runner's own tests (RFC-0003 "What ships it": watchdog and infra tests run on a small task,
never on task 1). One short instruction, one file to create. Not a benchmark task: its runs are never reported.

- `PROMPT.md` is delivered byte-identical as omp's first message, like task 1.
- `starter/` holds one README so the workspace is not empty.
- `task.json` and `environment.lock.json` are written by `lmark task-manifest --task 00-smoke`.
