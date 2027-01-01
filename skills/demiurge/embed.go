// Package demiurge contains the skill shipped with the Demiurge executable.
package demiurge

import _ "embed"

// Content is the installed OpenCode skill.
//
//go:embed SKILL.md
var Content []byte
