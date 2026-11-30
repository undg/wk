package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestE2ERetryUsesCallerWorktreeAndOwningConfigWithoutSwitchingSessions(t *testing.T) {
	for _, bare := range []bool{false, true} {
		name := "traditional"
		if bare {
			name = "bare"
		}
		t.Run(name, func(t *testing.T) {
			p := newTestProject(t, `setup = ["printf first >> setup.marker", "printf second >> setup.marker"]`, bare)
			p.root = mustRealPath(t, p.root)
			dir := filepath.Join(p.root, ".wk", "target")
			testGit(t, p.root, "worktree", "add", "--detach", dir, "main")
			subdir := filepath.Join(dir, "nested", "directory")
			mustMkdirAll(t, subdir)
			mustWriteFile(t, filepath.Join(dir, ".wk.toml"), `setup = ["touch wrong-config"]`)
			statePath := filepath.Join(p.fakeState, "herdr-workspaces")
			mustWriteFile(t, statePath, "w0\t"+p.root+"\t[WARN] [review] custom title\nw1\t"+dir+"\t[WARN] [review] custom title\n")
			checkpoint := filepath.Join(gitOutput(t, p, dir, "rev-parse", "--absolute-git-dir"), "wk-setup-complete")

			// An explicit retry also runs legacy setup with no checkpoint, and
			// reruns all steps after a previously successful attempt.
			for _, want := range []string{"firstsecond", "firstsecondfirstsecond"} {
				got := p.runAt(subdir, "", "retry")
				mustSucceed(t, got)
				mustContain(t, got.output, "setup complete")
				mustEqual(t, mustReadFile(t, filepath.Join(dir, "setup.marker")), want)
				mustEqual(t, mustReadFile(t, checkpoint), "complete\n")
				mustEqual(t, mustReadFile(t, statePath), "w0\t"+p.root+"\t[WARN] [review] custom title\nw1\t"+dir+"\t[review] custom title\n")
			}
			for _, path := range []string{filepath.Join(p.root, "setup.marker"), filepath.Join(dir, "wrong-config"), filepath.Join(subdir, "setup.marker")} {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("setup used the wrong config or directory: %s (%v)", path, err)
				}
			}
			mustEqual(t, gitOutput(t, p, dir, "rev-parse", "--abbrev-ref", "HEAD"), "HEAD")
			log := mustReadFile(t, filepath.Join(p.fakeState, "herdr.log"))
			mustNotContain(t, log, "workspace focus")
			mustNotContain(t, log, "worktree open")
			mustNotContain(t, log, "workspace close")
			mustEqual(t, readIfExists(t, filepath.Join(p.fakeState, "tmux.log")), "")
		})
	}
}

func TestE2ERetryFailureStopsSetupAndPreservesFailureUntilExplicitRetry(t *testing.T) {
	p := newTestProject(t, `setup = ["printf first >> setup.marker", "echo retry-command-failed >&2; exit 23", "touch should-not-run"]`, false)
	p.root = mustRealPath(t, p.root)
	dir := filepath.Join(p.root, ".wk", "repair")
	testGit(t, p.root, "worktree", "add", "-b", "repair", dir)
	statePath := filepath.Join(p.fakeState, "herdr-workspaces")
	mustWriteFile(t, statePath, "w0\t"+dir+"\t[custom] title\n")
	checkpoint := filepath.Join(gitOutput(t, p, dir, "rev-parse", "--absolute-git-dir"), "wk-setup-complete")
	mustWriteFile(t, checkpoint, "complete\n")

	got := p.runAt(dir, "", "retry")
	mustFail(t, got)
	mustContain(t, got.output, "retry-command-failed")
	mustContain(t, got.output, "exit status 23")
	mustContain(t, got.output, setupWarning)
	mustEqual(t, mustReadFile(t, checkpoint), "failed\n")
	mustEqual(t, mustReadFile(t, statePath), "w0\t"+dir+"\t[WARN] [custom] title\n")
	if _, err := os.Stat(filepath.Join(dir, "should-not-run")); !os.IsNotExist(err) {
		t.Fatalf("setup continued after failure: %v", err)
	}
	mustNotContain(t, mustReadFile(t, filepath.Join(p.fakeState, "herdr.log")), "workspace focus")

	got = p.run("", "add", "repair")
	mustSucceed(t, got)
	mustContain(t, got.output, setupWarning)
	mustEqual(t, mustReadFile(t, filepath.Join(dir, "setup.marker")), "first")

	mustWriteFile(t, filepath.Join(p.root, ".wk.toml"), `setup = ["printf repaired >> setup.marker"]`)
	got = p.runAt(dir, "", "retry")
	mustSucceed(t, got)
	mustEqual(t, mustReadFile(t, filepath.Join(dir, "setup.marker")), "firstrepaired")
	mustEqual(t, mustReadFile(t, checkpoint), "complete\n")
	mustEqual(t, mustReadFile(t, statePath), "w0\t"+dir+"\t[custom] title\n")
}

func TestE2ERetryRunsMainCheckoutSetupRegardlessOfCheckpointWithoutSession(t *testing.T) {
	for _, checkpointState := range []string{"pending", "failed", "future"} {
		t.Run(checkpointState, func(t *testing.T) {
			p := newTestProject(t, `setup = ['test "$(cat "$(git rev-parse --git-path wk-setup-complete)")" = failed', 'printf setup > setup.marker']`, false)
			checkpoint := filepath.Join(p.root, ".git", "wk-setup-complete")
			mustWriteFile(t, checkpoint, checkpointState+"\n")
			got := p.run("", "retry", "--tmux")
			mustSucceed(t, got)
			mustEqual(t, mustReadFile(t, filepath.Join(p.root, "setup.marker")), "setup")
			mustEqual(t, mustReadFile(t, checkpoint), "complete\n")
			mustEqual(t, readIfExists(t, filepath.Join(p.fakeState, "tmux.log")), "")
			mustEqual(t, readIfExists(t, filepath.Join(p.fakeState, "herdr.log")), "")
		})
	}
}

func TestE2ERetryCheckpointErrorsRemainFatal(t *testing.T) {
	for _, phase := range []string{"before commands", "after commands"} {
		t.Run(phase, func(t *testing.T) {
			config := `setup = ["touch setup.marker"]`
			if phase == "after commands" {
				config = `setup = ['touch setup.marker; checkpoint=$(git rev-parse --git-path wk-setup-complete); rm "$checkpoint"; mkdir "$checkpoint"']`
			}
			p := newTestProject(t, config, false)
			p.root = mustRealPath(t, p.root)
			checkpoint := filepath.Join(p.root, ".git", "wk-setup-complete")
			if phase == "before commands" {
				mustMkdirAll(t, checkpoint)
			}
			statePath := filepath.Join(p.fakeState, "herdr-workspaces")
			mustWriteFile(t, statePath, "w0\t"+p.root+"\t[WARN] existing label\n")
			got := p.run("", "retry")
			mustFail(t, got)
			mustContain(t, got.output, "writing setup checkpoint")
			mustEqual(t, mustReadFile(t, statePath), "w0\t"+p.root+"\t[WARN] existing label\n")
			if phase == "before commands" {
				if _, err := os.Stat(filepath.Join(p.root, "setup.marker")); !os.IsNotExist(err) {
					t.Fatalf("setup ran despite checkpoint error: %v", err)
				}
			}
		})
	}
}

func TestE2ERetryBackendFailuresDoNotFailSuccessfulSetup(t *testing.T) {
	for _, failure := range []string{"rename failure", "unavailable backend"} {
		t.Run(failure, func(t *testing.T) {
			p := newTestProject(t, `setup = ["touch setup.marker"]`, false)
			p.root = mustRealPath(t, p.root)
			statePath := filepath.Join(p.fakeState, "herdr-workspaces")
			mustWriteFile(t, statePath, "w0\t"+p.root+"\t[WARN] existing label\n")
			if failure == "rename failure" {
				mustWriteFile(t, filepath.Join(p.fakeState, "herdr-rename-fail"), "")
			} else {
				mustWriteFile(t, filepath.Join(filepath.Dir(p.fakeState), "fake-bin", "herdr"), "#!/bin/sh\nexit 1\n")
			}
			got := p.run("", "retry")
			mustSucceed(t, got)
			mustContain(t, got.output, "could not update setup warning")
			mustEqual(t, mustReadFile(t, filepath.Join(p.root, ".git", "wk-setup-complete")), "complete\n")
			mustEqual(t, mustReadFile(t, statePath), "w0\t"+p.root+"\t[WARN] existing label\n")
		})
	}
}

func TestE2ERetryEmptySetupIsNoOpAndBareRootIsRejected(t *testing.T) {
	p := newTestProject(t, `setup = []`, false)
	checkpoint := filepath.Join(p.root, ".git", "wk-setup-complete")
	mustWriteFile(t, checkpoint, "failed\n")
	got := p.run("", "retry")
	mustSucceed(t, got)
	mustContain(t, got.output, "no setup steps configured")
	mustEqual(t, mustReadFile(t, checkpoint), "failed\n")
	mustEqual(t, readIfExists(t, filepath.Join(p.fakeState, "herdr.log")), "")

	p = newTestProject(t, `setup = ["touch should-not-run"]`, true)
	got = p.run("", "retry")
	mustFail(t, got)
	mustContain(t, got.output, "finding current worktree")
	if _, err := os.Stat(filepath.Join(p.root, "should-not-run")); !os.IsNotExist(err) {
		t.Fatalf("setup ran outside a checkout: %v", err)
	}
}
