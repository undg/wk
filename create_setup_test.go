package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateRespectsSetupCheckpoints(t *testing.T) {
	for _, tc := range []struct {
		name, checkpoint string
		sessionExists    bool
		noSteps          bool
		retry            bool
		wantSetup        bool
		wantWarning      bool
	}{
		{name: "unattempted setup runs", checkpoint: "not-started", wantSetup: true},
		{name: "existing session skips unattempted setup", checkpoint: "not-started", sessionExists: true},
		{name: "old pending setup warns without replay", checkpoint: "pending", wantWarning: true},
		{name: "failed setup warns without replay", checkpoint: "failed", wantWarning: true},
		{name: "explicit retry runs pending setup", checkpoint: "pending", retry: true, wantSetup: true},
		{name: "explicit retry runs failed setup", checkpoint: "failed", retry: true, wantSetup: true},
		{name: "explicit retry works with existing session", checkpoint: "failed", sessionExists: true, retry: true, wantSetup: true},
		{name: "completed setup stays complete", checkpoint: "complete", retry: true},
		{name: "legacy setup is not repeated", retry: true},
		{name: "unrecognized checkpoint is preserved", checkpoint: "future", retry: true},
		{name: "existing session warns without replay", checkpoint: "failed", sessionExists: true, wantWarning: true},
		{name: "empty setup leaves pending checkpoint", checkpoint: "pending", noSteps: true},
		{name: "empty setup does not read checkpoint", checkpoint: "directory", noSteps: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			config := `setup = ["printf setup >> setup.marker"]`
			if tc.noSteps {
				config = "setup = []"
			}
			p := newTestProject(t, config, false)
			enterTestProject(t, p, p.root)
			dir := filepath.Join(p.root, ".wk", "resume")
			testGit(t, p.root, "worktree", "add", "-b", "resume", dir)
			checkpoint, err := setupCheckpointPath(dir)
			if err != nil {
				t.Fatal(err)
			}
			switch tc.checkpoint {
			case "":
			case "directory":
				mustMkdirAll(t, checkpoint)
			default:
				mustWriteFile(t, checkpoint, tc.checkpoint+"\n")
			}
			if tc.sessionExists {
				mustWriteFile(t, filepath.Join(p.fakeState, "tmux-sessions"), "resume [project]\n")
			}

			output, err := captureWorkflowOutput(t, func() error {
				return runCreateWithSetupRetry("resume", "", backendTmux, tc.retry)
			})
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantWarning {
				mustContain(t, output, setupWarning)
			} else {
				mustNotContain(t, output, setupWarning)
			}
			marker := filepath.Join(dir, "setup.marker")
			if tc.wantSetup {
				mustEqual(t, mustReadFile(t, marker), "setup")
				mustEqual(t, mustReadFile(t, checkpoint), "complete\n")
			} else {
				if _, err := os.Stat(marker); !os.IsNotExist(err) {
					t.Fatalf("setup unexpectedly ran: %v", err)
				}
				switch tc.checkpoint {
				case "":
					if _, err := os.Stat(checkpoint); !os.IsNotExist(err) {
						t.Fatalf("legacy checkpoint changed: %v", err)
					}
				case "directory":
					mustDir(t, checkpoint)
				default:
					mustEqual(t, mustReadFile(t, checkpoint), tc.checkpoint+"\n")
				}
			}
			log := mustReadFile(t, filepath.Join(p.fakeState, "tmux.log"))
			mustContain(t, log, "attach-session -t resume [project]")
			if tc.sessionExists {
				mustNotContain(t, log, "new-session")
				mustNotContain(t, log, setupWarning)
			} else {
				mustContain(t, log, "new-session")
				if tc.wantWarning {
					mustContain(t, log, setupWarning)
				} else {
					mustNotContain(t, log, setupWarning)
				}
			}
			mustNotContain(t, log, "send-keys")
		})
	}
}

func TestE2ECreateSetupFailureOpensSessionWithoutAutomaticReplay(t *testing.T) {
	for _, backend := range []string{backendHerdr, backendTmux} {
		t.Run(backend, func(t *testing.T) {
			p := newTestProject(t, `setup = ["printf first >> setup.marker", "echo dependency-install-failed >&2; exit 23", "touch should-not-run"]`, false)
			got := p.run("", "add", "repair", "--backend", backend)
			mustSucceed(t, got)
			mustContain(t, got.output, "dependency-install-failed")
			mustContain(t, got.output, "step failed:")
			mustContain(t, got.output, "exit status 23")
			mustContain(t, got.output, setupWarning)
			dir := filepath.Join(p.root, ".wk", "repair")
			mustEqual(t, mustReadFile(t, filepath.Join(dir, "setup.marker")), "first")
			if _, err := os.Stat(filepath.Join(dir, "should-not-run")); !os.IsNotExist(err) {
				t.Fatalf("steps after failure ran: %v", err)
			}
			logPath := filepath.Join(p.fakeState, backend+".log")
			log := mustReadFile(t, logPath)
			warningDisplay := setupWarning
			if backend == backendHerdr {
				warningDisplay = "[WARN] repair [project]"
			}
			mustContain(t, log, warningDisplay)

			// An existing terminal might be running an editor or agent. Warn in
			// the launching pane, but never inject commands into that terminal.
			mustWriteFile(t, logPath, "")
			got = p.run("", "add", "repair", "--backend", backend)
			mustSucceed(t, got)
			mustContain(t, got.output, setupWarning)
			mustNotContain(t, got.output, "running setup steps")
			mustNotContain(t, mustReadFile(t, logPath), setupWarning)
			mustEqual(t, mustReadFile(t, filepath.Join(dir, "setup.marker")), "first")

			// Closing the session must not turn a future add into a setup retry.
			stateFile := "herdr-workspaces"
			if backend == backendTmux {
				stateFile = "tmux-sessions"
			}
			mustWriteFile(t, filepath.Join(p.fakeState, stateFile), "")
			got = p.run("", "add", "repair", "--backend", backend)
			mustSucceed(t, got)
			mustContain(t, got.output, setupWarning)
			mustNotContain(t, got.output, "running setup steps")
			mustContain(t, mustReadFile(t, logPath), warningDisplay)
			mustEqual(t, mustReadFile(t, filepath.Join(dir, "setup.marker")), "first")

			mustWriteFile(t, filepath.Join(p.root, ".wk.toml"), `setup = ["printf repaired >> setup.marker"]`)
			got = p.run("", "add", "--retry-setup", "repair", "--backend", backend)
			mustSucceed(t, got)
			mustNotContain(t, got.output, setupWarning)
			mustEqual(t, mustReadFile(t, filepath.Join(dir, "setup.marker")), "firstrepaired")
			enterTestProject(t, p, p.root)
			state, err := readSetupState(dir)
			if err != nil {
				t.Fatal(err)
			}
			if state != setupComplete {
				t.Fatalf("successful retry checkpoint = %q, want complete", state)
			}
		})
	}
}

func TestE2ECreateInterruptedSetupWarnsAndOpensSession(t *testing.T) {
	p := newTestProject(t, `setup = ['kill -INT $$', 'touch should-not-run']`, false)
	got := p.run("", "add", "interrupted", "--tmux")
	mustSucceed(t, got)
	mustContain(t, got.output, "step failed:")
	mustContain(t, got.output, "interrupt")
	mustContain(t, got.output, setupWarning)
	dir := filepath.Join(p.root, ".wk", "interrupted")
	if _, err := os.Stat(filepath.Join(dir, "should-not-run")); !os.IsNotExist(err) {
		t.Fatalf("steps after interruption ran: %v", err)
	}
	got = p.run("", "add", "interrupted", "--tmux")
	mustSucceed(t, got)
	mustContain(t, got.output, setupWarning)
	mustNotContain(t, got.output, "running setup steps")
}

func TestE2ECreateFailedSetupSurvivesBackendFailureWithoutReplay(t *testing.T) {
	p := newTestProject(t, `setup = ["printf attempt >> setup.marker; exit 1"]`, false)
	failure := filepath.Join(p.fakeState, "herdr-open-fail")
	mustWriteFile(t, failure, "")
	got := p.run("", "add", "repair")
	mustFail(t, got)
	mustContain(t, got.output, "creating herdr session failed")
	mustContain(t, got.output, setupWarning)
	if err := os.Remove(failure); err != nil {
		t.Fatal(err)
	}
	got = p.run("", "add", "repair")
	mustSucceed(t, got)
	mustContain(t, got.output, setupWarning)
	mustNotContain(t, got.output, "running setup steps")
	mustEqual(t, mustReadFile(t, filepath.Join(p.root, ".wk", "repair", "setup.marker")), "attempt")
	mustContain(t, mustReadFile(t, filepath.Join(p.fakeState, "herdr.log")), "--label [WARN] repair [project]")
}

func TestCreateSetupFailureReleasesProgressBeforeAttaching(t *testing.T) {
	p := newTestProject(t, `setup = ["exit 1"]`, false)
	enableE2EHerdrProgress(p)
	enterTestProject(t, p, p.root)
	if err := runCreate("repair", "", backendHerdr); err != nil {
		t.Fatal(err)
	}
	log := mustReadFile(t, filepath.Join(p.fakeState, "herdr.log"))
	release, focus := strings.Index(log, "pane release-agent"), strings.Index(log, "workspace focus")
	if strings.Count(log, "pane release-agent") != 1 || focus < 0 || release > focus {
		t.Fatalf("must release progress once before attaching:\n%s", log)
	}
	mustContain(t, log, "worktree open")
}

func TestCreateStopsBeforeSessionWhenSetupCheckpointCannotBeRead(t *testing.T) {
	p := newTestProject(t, `setup = ["touch setup.marker"]`, false)
	enterTestProject(t, p, p.root)
	dir := filepath.Join(p.root, ".wk", "resume")
	testGit(t, p.root, "worktree", "add", "-b", "resume", dir)
	checkpoint, err := setupCheckpointPath(dir)
	if err != nil {
		t.Fatal(err)
	}
	mustMkdirAll(t, checkpoint)

	err = runCreate("resume", "", backendTmux)
	if err == nil {
		t.Fatal("unreadable checkpoint unexpectedly succeeded")
	}
	mustContain(t, err.Error(), "reading setup checkpoint")
	if _, err := os.Stat(filepath.Join(dir, "setup.marker")); !os.IsNotExist(err) {
		t.Fatalf("setup ran despite unreadable checkpoint: %v", err)
	}
	log := mustReadFile(t, filepath.Join(p.fakeState, "tmux.log"))
	mustNotContain(t, log, "new-session")
	mustNotContain(t, log, "attach-session")
}

func TestWorktreeSetupRecordsIncompleteAttemptBeforeRunningCommands(t *testing.T) {
	p := newTestProject(t, "", false)
	enterTestProject(t, p, p.root)
	if err := markSetupNotStarted(p.root); err != nil {
		t.Fatal(err)
	}
	state, err := runWorktreeSetup(p.root, []string{
		`checkpoint=$(git rev-parse --git-path wk-setup-complete); test "$(cat "$checkpoint")" = failed`,
		`printf setup >> setup.marker`,
	}, false, false)
	if err != nil || state != setupComplete {
		t.Fatalf("setup failed: state=%q, err=%v", state, err)
	}
	mustEqual(t, mustReadFile(t, filepath.Join(p.root, "setup.marker")), "setup")
}

func TestWorktreeSetupReportsCompletionCheckpointFailure(t *testing.T) {
	p := newTestProject(t, "", false)
	enterTestProject(t, p, p.root)
	if err := markSetupNotStarted(p.root); err != nil {
		t.Fatal(err)
	}
	_, err := runWorktreeSetup(p.root, []string{
		`printf setup >> setup.marker`,
		`checkpoint=$(git rev-parse --git-path wk-setup-complete); rm "$checkpoint"; mkdir "$checkpoint"`,
	}, false, false)
	if err == nil {
		t.Fatal("completion checkpoint failure unexpectedly succeeded")
	}
	mustContain(t, err.Error(), "writing setup checkpoint")
	mustEqual(t, mustReadFile(t, filepath.Join(p.root, "setup.marker")), "setup")
}
