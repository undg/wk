package main

import (
	"os"
	"os/exec"
)

// tmuxBackend adapts the tmux helpers below to sessionBackend. tmux
// addresses sessions by name, so session.Dir only matters when creating one.
type tmuxBackend struct{}

func (tmuxBackend) Kind() string { return backendTmux }

func (tmuxBackend) Has(s session) bool { return tmuxHasSession(s.Name) }

func (tmuxBackend) Create(s session) error { return tmuxNewDetachedSession(s) }

func (tmuxBackend) Kill(s session) error { return tmuxKillSession(s.Name) }

func (tmuxBackend) AttachOrSwitch(s session) error { return tmuxAttachOrSwitch(s.Name) }

func tmuxHasSession(name string) bool {
	cmd := exec.Command("tmux", "has-session", "-t", "="+name)
	return cmd.Run() == nil
}

func tmuxKillSession(name string) error {
	cmd := exec.Command("tmux", "kill-session", "-t", name)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

func tmuxNewDetachedSession(s session) error {
	args := []string{"new-session", "-d", "-s", s.Name, "-c", s.Dir}
	if s.Warning != "" {
		args = append(args, "/bin/sh", "-c", tmuxWarningStartup(s.Warning))
	}
	cmd := exec.Command("tmux", args...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// tmuxWarningStartup prints before the configured startup command, rather than
// sending keystrokes to a shell that may already be running an editor or agent.
// Read options inside the new pane: there may be no tmux server before creation.
func tmuxWarningStartup(warning string) string {
	return "printf '%s\\n' " + shellQuote(warning) + `
shell=$(tmux show-options -gv default-shell) || shell=${SHELL:-/bin/sh}
command=$(tmux show-options -gv default-command) || command=
if [ -n "$command" ]; then
	exec "$shell" -c "$command"
fi
exec "$shell" -l`
}

func tmuxAttachOrSwitch(name string) error {
	var cmd *exec.Cmd
	if os.Getenv("TMUX") != "" {
		cmd = exec.Command("tmux", "switch-client", "-t", name)
	} else {
		cmd = exec.Command("tmux", "attach-session", "-t", name)
	}
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
