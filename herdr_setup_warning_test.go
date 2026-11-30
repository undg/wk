package main

import (
	"path/filepath"
	"testing"
)

func TestE2EHerdrSetupWarningPrecedesBadgesAndPreservesExistingLabels(t *testing.T) {
	p := newTestProject(t, `setup = ["exit 1"]`, false)
	got := p.run("", "add", "repair", "review")
	mustSucceed(t, got)
	statePath := filepath.Join(p.fakeState, "herdr-workspaces")
	dir := filepath.Join(p.root, ".wk", "repair")
	mustEqual(t, mustReadFile(t, statePath), "w0\t"+dir+"\t[WARN] [review] repair [project]\n")
	mustEqual(t, gitOutput(t, p, dir, "branch", "--show-current"), "repair")

	// Labels may have been changed by the user or another tool. Add the warning
	// without replacing their title or prefixes when no new badge is supplied.
	mustWriteFile(t, statePath, "w0\t"+dir+"\t[custom] user title\n")
	for attempt := 0; attempt < 2; attempt++ {
		got = p.run("", "add", "repair")
		mustSucceed(t, got)
		mustEqual(t, mustReadFile(t, statePath), "w0\t"+dir+"\t[WARN] [custom] user title\n")
	}

	got = p.run("", "add", "repair", "new-badge")
	mustSucceed(t, got)
	mustEqual(t, mustReadFile(t, statePath), "w0\t"+dir+"\t[WARN] [new-badge] repair [project]\n")

	// A successful explicit retry clears only the managed leading warning.
	mustWriteFile(t, filepath.Join(p.root, ".wk.toml"), `setup = ["printf repaired >> setup.marker"]`)
	for attempt := 0; attempt < 2; attempt++ {
		got = p.run("", "add", "repair", "--retry-setup")
		mustSucceed(t, got)
		mustEqual(t, mustReadFile(t, statePath), "w0\t"+dir+"\t[new-badge] repair [project]\n")
		mustEqual(t, mustReadFile(t, filepath.Join(dir, "setup.marker")), "repaired")
	}
	mustNotContain(t, mustReadFile(t, filepath.Join(p.fakeState, "herdr.log")), "pane run")
	mustNotContain(t, mustReadFile(t, filepath.Join(p.fakeState, "herdr.log")), "send-text")
}

func TestE2EHerdrSetupWarningDoesNotDuplicateWarnBadge(t *testing.T) {
	p := newTestProject(t, `setup = ["exit 1"]`, false)
	for attempt := 0; attempt < 2; attempt++ {
		got := p.run("", "add", "repair", "WARN")
		mustSucceed(t, got)
		mustEqual(t, mustReadFile(t, filepath.Join(p.fakeState, "herdr-workspaces")),
			"w0\t"+filepath.Join(p.root, ".wk", "repair")+"\t[WARN] repair [project]\n")
	}
}

func TestE2EHerdrWarningRenameFailureDoesNotBlockRepairAccess(t *testing.T) {
	p := newTestProject(t, `setup = ["exit 1"]`, false)
	got := p.run("", "add", "repair")
	mustSucceed(t, got)
	dir := filepath.Join(p.root, ".wk", "repair")
	mustWriteFile(t, filepath.Join(p.fakeState, "herdr-workspaces"), "w0\t"+dir+"\tuser title\n")
	mustWriteFile(t, filepath.Join(p.fakeState, "herdr-rename-fail"), "")
	logPath := filepath.Join(p.fakeState, "herdr.log")
	mustWriteFile(t, logPath, "")
	got = p.run("", "add", "repair")
	mustSucceed(t, got)
	mustContain(t, got.output, "could not update setup warning on herdr workspace")
	mustContain(t, mustReadFile(t, logPath), "workspace focus w0")
	mustNotContain(t, mustReadFile(t, logPath), "worktree open")
}
