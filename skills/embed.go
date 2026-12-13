// Package skills contains only the reviewed files distributed by Mu MCP.
package skills

import "embed"

// Explicit paths prevent unrelated files in a developer checkout entering the bundle.
//
//go:embed mu-html/SKILL.md mu-html/references/blocks.md mu-html/references/mail-delivery.md
//go:embed mu-html/agents/openai.yaml mu-html/scripts/measure.cjs
var Files embed.FS
