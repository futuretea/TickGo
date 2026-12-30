package skills

import "embed"

// FS embeds the repository-bundled TickGo Agent Skill files so desktop builds
// can install or refresh local Agent skills without network access or drift.
//
//go:embed tickgo/SKILL.md tickgo/references/cli-and-mcp.md
var FS embed.FS
