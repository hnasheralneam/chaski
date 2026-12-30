package updates

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"time"

	"chaski/internal/config"
)

const (
	// autoPatchEnv is the setting in the .env of CHASKI_HOME. The host's updater reads the same entry.
	autoPatchEnv = "CHASKI_AUTO_PATCH"
	// hostUpdaterEnv says whether a timer on the host installs the patches. The installer sets it.
	hostUpdaterEnv = "CHASKI_HOST_UPDATER"
	autoPatchHour  = 3 // local time, an hour before the host's updater
	autoPatchPoll  = 10 * time.Minute
	// lastAutoPatch was modified when Chaski last looked for a patch to install by itself. Backups leave .update-* out.
	lastAutoPatch = ".update-auto-checked"
)

// ErrAutomaticBlocked is returned when automatic patches cannot be switched on or off from inside Chaski.
var ErrAutomaticBlocked = errors.New("automatic patches cannot be changed here")

// automaticBlocked says why this installation cannot switch automatic patches, or nothing.
func (c *Checker) automaticBlocked() string {
	s := c.status
	switch {
	case s.Managed:
		return ErrManaged.Error() + "."
	case s.State == "disabled":
		return "Update checks are off."
	case s.Channel != "release" || !stable.MatchString(s.Installed):
		return "Only versioned releases can install patches by themselves."
	case s.Pin != "":
		return "Chaski is pinned to " + s.Pin + "."
	case c.hostUpdater:
		return ""
	case s.Mode == "container":
		return "Needs Chaski's updater on the host. To set it up, run the installer again as a user who may use containers without sudo: " + s.UpgradeCommand
	}
	bin, err := c.binaryPath()
	if err == nil {
		var f *os.File
		if f, err = os.CreateTemp(filepath.Dir(bin), ".chaski-upgrade-*"); err == nil {
			_ = f.Close()
			_ = os.Remove(f.Name())
		}
	}
	if err != nil {
		return "Chaski may not replace its own program: " + err.Error()
	}
	return ""
}

// automatic reports whether patches install themselves. The choice made in Chaski wins over the installer's.
func (c *Checker) automatic(s Status) bool {
	if s.Managed {
		return false
	}
	installed := os.Getenv(autoPatchEnv) == "yes"
	if s.AutomaticBlocked != "" {
		// A container set up before Chaski could switch this may still have a timer that follows the installer's choice.
		return installed && s.Mode == "container" && s.Channel == "release" && s.Pin == "" && s.State != "disabled" && s.State != "unknown"
	}
	vars, err := config.ReadDotEnv(filepath.Join(c.home, ".env"))
	if err != nil {
		log.Printf("updates: read .env: %v", err)
		return false
	}
	if v := vars[autoPatchEnv]; v != "" {
		return v == "yes"
	}
	return installed
}

// SetAutomatic switches automatic patches on or off.
func (c *Checker) SetAutomatic(on bool) (Status, error) {
	c.mu.RLock()
	blocked := c.status.AutomaticBlocked
	c.mu.RUnlock()
	if blocked != "" {
		return c.Status(), fmt.Errorf("%w: %s", ErrAutomaticBlocked, blocked)
	}
	value := "no"
	if on {
		value = "yes"
		c.markAutomatic(time.Now()) // the first one comes at night, not right away
	}
	path := filepath.Join(c.home, ".env")
	err := config.SetDotEnv(path, autoPatchEnv, value)
	if err == nil && !c.hostUpdater {
		// Tells the installer that Chaski does this itself, so that an upgrade adds no service and no timer for it.
		err = config.SetDotEnv(path, hostUpdaterEnv, "no")
	}
	if err != nil {
		return c.Status(), fmt.Errorf("save automatic patches: %w", err)
	}
	return c.Status(), nil
}

// runAutomatic installs patches at night where no timer on the host does. After a night spent switched off or asleep,
// it catches up.
func (c *Checker) runAutomatic(ctx context.Context) {
	ticker := time.NewTicker(autoPatchPoll)
	defer ticker.Stop()
	for {
		c.patchIfDue(ctx, time.Now())
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (c *Checker) patchIfDue(ctx context.Context, now time.Time) {
	if !c.Status().Automatic {
		return
	}
	info, err := os.Stat(filepath.Join(c.home, lastAutoPatch))
	if err != nil {
		c.markAutomatic(now)
		return
	}
	if !patchDue(info.ModTime(), now) {
		return
	}
	s, ok := c.performCheck(ctx)
	if !ok {
		return // offline perhaps, so the next round tries again
	}
	c.markAutomatic(now)
	if s.Patch == "" || !s.Automatic {
		return
	}
	if s.Upgrade != nil && s.Upgrade.State != "idle" && s.Upgrade.State != "failed" {
		return // one is under way already
	}
	log.Printf("updates: installing patch %s", s.Patch)
	if _, err := c.StartUpgrade(s.Patch, false); err != nil {
		log.Printf("updates: automatic patch: %v", err)
	}
}

// patchDue reports whether the most recent patch hour came after last.
func patchDue(last, now time.Time) bool {
	hour := time.Date(now.Year(), now.Month(), now.Day(), autoPatchHour, 0, 0, 0, now.Location())
	if hour.After(now) {
		hour = time.Date(now.Year(), now.Month(), now.Day()-1, autoPatchHour, 0, 0, 0, now.Location())
	}
	return last.Before(hour)
}

func (c *Checker) markAutomatic(now time.Time) {
	path := filepath.Join(c.home, lastAutoPatch)
	err := os.WriteFile(path, nil, 0o600)
	if err == nil {
		err = os.Chtimes(path, now, now)
	}
	if err != nil {
		log.Printf("updates: %v", err)
	}
}
