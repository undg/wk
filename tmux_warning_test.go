package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestTmuxSetupWarningPreservesStartupAndStaysLiteral(t *testing.T) {
	for _, customCommand := range []bool{false, true} {
		name := "configured login shell"
		if customCommand {
			name = "configured startup command"
		}
		t.Run(name, func(t *testing.T) {
			p := newTestProject(t, "", false)
			enterTestProject(t, p, p.root)
			shell := filepath.Join(p.root, "shell's path")
			mustWriteExecutable(t, shell, "#!/bin/sh\nprintf 'login shell: %s\\n' \"$*\"\n")
			t.Setenv("WK_FAKE_TMUX_SHELL", shell)
			wantStartup := "login shell: -l\n"
			if customCommand {
				t.Setenv("WK_FAKE_TMUX_SHELL", "/bin/sh")
				t.Setenv("WK_FAKE_TMUX_COMMAND", "printf 'configured startup\\n'")
				wantStartup = "configured startup\n"
			}
			warning := "WARNING: .wk.toml setup failed; $(touch injected) 'quoted' %s"
			if err := (tmuxBackend{}).Create(session{Name: "repair", Dir: p.root, Warning: warning}); err != nil {
				t.Fatal(err)
			}
			startup := mustReadFile(t, filepath.Join(p.fakeState, "tmux-startup"))
			cmd := exec.Command("/bin/sh", "-c", startup)
			cmd.Dir = p.root
			out, err := cmd.CombinedOutput()
			if err != nil {
				t.Fatalf("startup failed: %v\n%s", err, out)
			}
			mustEqual(t, string(out), warning+"\n"+wantStartup)
			if _, err := os.Stat(filepath.Join(p.root, "injected")); !os.IsNotExist(err) {
				t.Fatalf("warning was executed as shell code: %v", err)
			}
		})
	}
}

func TestTmuxWarningOptionFailureFallsBackToShell(t *testing.T) {
	p := newTestProject(t, "", false)
	enterTestProject(t, p, p.root)
	t.Setenv("SHELL", "/bin/sh")
	mustWriteFile(t, filepath.Join(p.fakeState, "tmux-options-fail"), "")
	if err := (tmuxBackend{}).Create(session{Name: "repair", Dir: p.root, Warning: setupWarning}); err != nil {
		t.Fatal(err)
	}
	startup := mustReadFile(t, filepath.Join(p.fakeState, "tmux-startup"))
	cmd := exec.Command("/bin/sh", "-c", startup)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("fallback shell failed: %v\n%s", err, out)
	}
	mustContain(t, string(out), setupWarning)
	mustEqual(t, mustReadFile(t, filepath.Join(p.fakeState, "tmux-sessions")), "repair\n")
}
