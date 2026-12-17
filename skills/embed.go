package skills

import _ "embed"

//go:embed studio/ai-development/SKILL.md
var aiDevelopmentSkill string

// AIDevelopmentSkill returns the embedded Agent Skill for Database MCP Studio.
func AIDevelopmentSkill() string {
	return aiDevelopmentSkill
}
