package main

import (
	"fmt"
	"io"
	"strings"
)

const helpText = `Demiurge — local task and session manager

Usage: demiurge <command>

Daemon and skill:
  serve                         Run the daemon in the foreground on 127.0.0.1:7890.
                                Stop it with Ctrl+C.
  ui                            Open the web UI (the daemon must be running).
  version                       Print the installed version.
  update                        Verify and install the latest GitHub release.
  sync-skill [--force]          Install the embedded OpenCode skill globally.

Agent commands (require a running daemon; output is JSON):
  workspace list [--json]       List workspaces and their numeric IDs.
  harness list [--json]         List configured harness types and instances.
  task list [--workspace ID] [--json]
                                List tasks, optionally filtered by workspace ID.
  task get --id ID [--json]     Read a task by numeric ID.
  task create --workspace ID --title TITLE [--description TEXT]
                                Capture a new Todo task in a workspace.
  task update --id ID [--title TITLE] [--description TEXT]
                                Update task metadata; provide at least one field.
                                An empty description clears it.
  task bind-session --id ID --harness TYPE --instance INSTANCE --session-id ID
                                Bind an existing session to a task.
  help                          Show this help without contacting the daemon.

Examples:
  demiurge workspace list
  demiurge harness list
  demiurge task create --workspace 1 --title "Investigate issue"
  demiurge task update --id 42 --description "Agreed plan"
  demiurge task bind-session --id 42 --harness opencode \
    --instance http://127.0.0.1:4096 --session-id ses_example

IDs and values in examples are placeholders. Obtain the actual task, harness,
instance and external session ID before binding; do not infer session identity
from the current directory. A session can belong to only one task. Check
existing records before retrying a creation whose result is uncertain.

All agent commands emit JSON by default; --json is also accepted. The daemon
creates the agent credential under DEMI_HOME (default ~/.demiurge). Do not
share it. Agent credentials cannot start tasks or change lifecycle: use the UI.
The local user UI and unrestricted processes running as the same user are
not isolated by agent credentials.

sync-skill installs to $XDG_CONFIG_HOME/opencode/skills/demiurge, or
~/.config/opencode/skills/demiurge when XDG_CONFIG_HOME is unset. It preserves
a different existing skill unless --force is supplied.
OpenCode project skills with the same ID take precedence over the global skill.
`

func showHelp(out io.Writer, args []string) error {
	if len(args) > 0 && args[0] != "task" && args[0] != "workspace" && args[0] != "harness" &&
		args[0] != "serve" && args[0] != "ui" && args[0] != "version" && args[0] != "update" && args[0] != "sync-skill" {
		return fmt.Errorf("unknown help topic: %s", strings.Join(args, " "))
	}
	_, err := io.WriteString(out, helpText)
	return err
}
