package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/daussho/demiurge/skills/demiurge"
)

func syncSkill(dir string, force bool, out io.Writer) error {
	target := filepath.Join(dir, "opencode", "skills", "demiurge", "SKILL.md")
	existing, err := os.ReadFile(target)
	if err == nil {
		if bytes.Equal(existing, demiurge.Content) {
			_, err = fmt.Fprintf(out, "Skill already up to date: %s\n", target)
			return err
		}
		if !force {
			return fmt.Errorf("skill already exists and differs: %s (use --force to replace it)", target)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(target), 0700); err != nil {
		return err
	}
	flags := os.O_WRONLY | os.O_CREATE
	if force {
		flags |= os.O_TRUNC
	} else {
		flags |= os.O_EXCL
	}
	f, err := os.OpenFile(target, flags, 0600)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(demiurge.Content)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	if closeErr != nil {
		return closeErr
	}
	_, err = fmt.Fprintf(out, "Skill installed: %s\n", target)
	return err
}

func runSyncSkill(args []string) error {
	force := false
	if len(args) == 1 && args[0] == "--force" {
		force = true
	} else if len(args) != 0 {
		return errors.New("usage: demiurge sync-skill [--force]")
	}
	dir := os.Getenv("XDG_CONFIG_HOME")
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(home, ".config")
	} else if !filepath.IsAbs(dir) {
		return errors.New("XDG_CONFIG_HOME must be an absolute path")
	}
	return syncSkill(dir, force, os.Stdout)
}
