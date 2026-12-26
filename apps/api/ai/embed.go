// Package ai holds Invoice Studio's runtime AI skills: one folder per skill
// under skills/, each with a SKILL.md (frontmatter name + description, then
// instructions) and optional reference files. They are embedded in the
// binary and loaded per task by internal/assistant.
package ai

import "embed"

// Skills is the skills/ folder.
//
//go:embed skills
var Skills embed.FS
