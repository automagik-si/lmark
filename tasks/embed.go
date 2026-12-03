package tasks

import (
	"embed"
	"io/fs"
)

//go:embed _starter-scene/realism.json _starter-scene/package.json _starter-scene/package-lock.json _starter-scene/vite.config.js _starter-scene/serve.mjs _starter-scene/index.html _starter-scene/rail.json _starter-scene/src/main.js _starter-scene/src/realism/*
//go:embed r-rain-window/* r-glass-counter/* r-wet-lot/* dusk-regatta/* last-call/*
//go:embed viewer/task.json viewer/PROMPT.md viewer/rubric.md
var builtinFS embed.FS

// BuiltinFS exposes the embedded v1.0 Realism-Bench tasks and pinned Three.js starter.
func BuiltinFS() fs.FS {
	return builtinFS
}
