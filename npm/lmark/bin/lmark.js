#!/usr/bin/env node
"use strict";

const { spawn } = require("child_process");
const fs = require("fs");
const path = require("path");

const PLATFORM_PACKAGES = {
  "linux-x64": "lmark-linux-x64",
  "linux-arm64": "lmark-linux-arm64",
  "darwin-arm64": "lmark-darwin-arm64",
  "darwin-x64": "lmark-darwin-x64",
};

function resolveBinary() {
  if (process.env.LMARK_BINARY_PATH) {
    return process.env.LMARK_BINARY_PATH;
  }

  const key = `${process.platform}-${process.arch}`;
  const pkg = PLATFORM_PACKAGES[key];
  if (!pkg) {
    console.error(
      `lmark: unsupported platform ${key}.\n` +
        `Supported platforms: ${Object.keys(PLATFORM_PACKAGES).join(", ")}.\n` +
        `You can still build from source with Go: go build -o bin/lmark ./cmd/lmark`
    );
    process.exit(1);
  }

  try {
    return require.resolve(`${pkg}/bin/lmark`);
  } catch (err) {
    console.error(
      `lmark: could not locate native binary package "${pkg}" for ${key}.\n` +
        `If you installed with --no-optional, reinstall with optional dependencies enabled.\n` +
        `Details: ${err.message}`
    );
    process.exit(1);
  }
}

const binPath = resolveBinary();
const env = { ...process.env };

if (!env.LMARK_TASKS_DIR) {
  const bundledTasks = path.join(__dirname, "..", "tasks");
  if (fs.existsSync(bundledTasks)) {
    env.LMARK_TASKS_DIR = bundledTasks;
  }
}

const child = spawn(binPath, process.argv.slice(2), {
  stdio: "inherit",
  env,
});

// Let the native Go binary (TUI wizard or agent PTY) handle Ctrl+C cleanly.
process.on("SIGINT", () => {});
process.on("SIGTERM", () => {
  if (!child.killed) {
    child.kill("SIGTERM");
  }
});

child.on("error", (err) => {
  console.error(`lmark: failed to launch ${binPath}: ${err.message}`);
  process.exit(1);
});

child.on("exit", (code, signal) => {
  if (signal) {
    const sigNum = { SIGHUP: 1, SIGINT: 2, SIGQUIT: 3, SIGTERM: 15 }[signal] || 1;
    process.exit(128 + sigNum);
  }
  process.exit(code ?? 0);
});
