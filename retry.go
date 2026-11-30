package main

import (
	"errors"
	"fmt"
	"os"
)

func runRetry(backendOverride string) error {
	// Configuration loading changes cwd. Resolve "." from the caller's
	// location, not the owning project root that holds .wk.toml.
	startDir, err := os.Getwd()
	if err != nil {
		return fmt.Errorf("resolving current directory: %w", err)
	}
	cfg, err := loadProjectConfig()
	if err != nil {
		return err
	}
	worktreeDir, err := resolveWorktreeTarget(".", startDir, cfg)
	if err != nil {
		return err
	}
	if len(cfg.Setup) == 0 {
		logInfo("no setup steps configured in .wk.toml")
		return nil
	}
	backend, err := newSessionBackend(cfg.SessionBackend, backendOverride)
	if err != nil {
		return err
	}

	finishProgress := startHerdrProgress(cfg.HerdrProgress)
	defer finishProgress()

	logInfo("retrying setup in: %s", worktreeDir)
	// Invoking retry is explicit consent to rerun the entire list, regardless
	// of the previous checkpoint. Record the attempt before any command runs.
	if err := writeSetupCheckpoint(worktreeDir, setupFailed); err != nil {
		return err
	}
	setupErr := runShellSteps(worktreeDir, cfg.Setup)
	if setupErr == nil {
		if err := markSetupComplete(worktreeDir); err != nil {
			return err
		}
	} else {
		logWarn("%s", setupWarning)
	}

	if backend.Kind() == backendHerdr {
		sess := session{Dir: worktreeDir}
		if setupErr != nil {
			sess.Warning = setupWarning
		}
		if err := (herdrBackend{}).UpdateLabel(sess, false, setupErr == nil); err != nil && !errors.Is(err, errNoWorkspace) {
			logWarn("could not update setup warning on herdr workspace: %s", err)
		}
	}
	if setupErr != nil {
		return setupErr
	}
	logOK("setup complete")
	return nil
}
