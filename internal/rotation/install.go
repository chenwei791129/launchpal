package rotation

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/unix"
	"howett.net/plist"
)

const (
	AgentLabel = "com.launchpal.rotator"
	binary     = "launchpal-rotator"
	agent      = AgentLabel + ".plist"
)

var (
	errJobMissing = errors.New("rotation job not found")
	errJobQuery   = errors.New("cannot query rotation job")
)

func launchctl(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "/bin/launchctl", args...).CombinedOutput()
	return launchctlResult(args[0], out, err, ctx.Err())
}

func launchctlResult(action string, out []byte, err, ctxErr error) error {
	if ctxErr != nil {
		return fmt.Errorf("launchctl %s: %w", action, ctxErr)
	}
	if err != nil {
		// Only print's service-not-found exit confirms absence. Even ENOENT
		// can mean that launchctl itself could not be started.
		var exit *exec.ExitError
		if action == "print" && errors.As(err, &exit) && exit.ExitCode() == 113 {
			return errJobMissing
		}
		return fmt.Errorf("launchctl %s: %w: %s", action, err, out)
	}
	return nil
}

func domain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

func (u *User) loaded() (bool, error) {
	err := u.launch("print", domain()+"/"+AgentLabel)
	if errors.Is(err, errJobMissing) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("%w: %w", errJobQuery, err)
	}
	return true, nil
}

func (u *User) job() ([]byte, error) {
	return plist.Marshal(map[string]any{
		"Label":            AgentLabel,
		"ProgramArguments": []string{filepath.Join(u.root, binary)},
		"StartInterval":    3600,
	}, plist.XMLFormat)
}

// Never overwrite or boot out a foreign job occupying our reserved label.
func (u *User) hasAgent() (bool, error) {
	b, err := readFile(filepath.Join(u.agents, agent))
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	expected, err := u.job()
	if err != nil {
		return false, err
	}
	if !bytes.Equal(b, expected) {
		return false, errors.New("conflicting rotation LaunchAgent")
	}
	return true, nil
}

func (u *User) syncBinary(d *os.File, update bool) (bool, error) {
	if !filepath.IsAbs(u.bundle) {
		return false, errors.New("missing bundled rotator")
	}
	src, err := os.Open(u.bundle)
	if err != nil {
		return false, err
	}
	defer closeFile(src)
	info, err := src.Stat()
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Mode()&0111 == 0 {
		return false, errors.New("invalid bundled rotator")
	}
	installed, err := openAt(d, binary, unix.O_RDONLY)
	if err == nil {
		defer closeFile(installed)
		st, err := checkFile(installed)
		if err != nil {
			return false, err
		}
		a, b := sha256.New(), sha256.New()
		if _, err = io.Copy(a, src); err != nil {
			return false, err
		}
		if _, err = io.Copy(b, installed); err != nil {
			return false, err
		}
		if bytes.Equal(a.Sum(nil), b.Sum(nil)) && st.Mode().Perm() == 0700 {
			return false, nil
		}
		if _, err = src.Seek(0, 0); err != nil {
			return false, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if !update {
		return true, nil
	}
	return false, publish(d, binary, 0700, false, func(f *os.File) error {
		n, e := io.Copy(f, src)
		if e == nil && n != info.Size() {
			return io.ErrUnexpectedEOF
		}
		return e
	})
}

func (u *User) install(d *os.File) error {
	exists, err := u.hasAgent()
	if err != nil {
		return err
	}
	loaded, err := u.loaded()
	if err != nil {
		return err
	}
	if loaded && !exists {
		return errors.New("rotation job label is already in use")
	}
	if _, err = u.syncBinary(d, true); err != nil {
		return err
	}
	if !exists {
		dir, err := directory(u.agents, true)
		if err != nil {
			return err
		}
		defer closeFile(dir)
		if err = trusted(dir); err != nil {
			return err
		}
		job, err := u.job()
		if err != nil {
			return err
		}
		if err = publish(dir, agent, 0600, true, func(f *os.File) error { _, e := f.Write(job); return e }); err != nil {
			return err
		}
	}
	if !loaded {
		if err := u.launch("bootstrap", domain(), filepath.Join(u.agents, agent)); err != nil {
			return err
		}
		loaded, err = u.loaded()
		if err != nil {
			return err
		}
		if !loaded {
			return errors.New("rotation job did not load")
		}
	}
	return nil
}

func unlink(dir *os.File, name string) error {
	err := unix.Unlinkat(int(dir.Fd()), name, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (u *User) checkOrphan() error {
	loaded, err := u.loaded()
	if err != nil {
		return err
	}
	if loaded {
		return errors.New("rotation job is still loaded but the plist or installation directory is missing; log out and back in, then retry uninstall")
	}
	return nil
}

func disarm(d *os.File) error {
	// Disarm first. An interrupted uninstall leaves at most an inert job.
	if err := unlink(d, configFile); err != nil {
		return err
	}
	return d.Sync()
}

func (u *User) remove(d *os.File) error {
	if err := disarm(d); err != nil {
		return err
	}
	exists, err := u.hasAgent()
	if err != nil {
		return err
	}
	if !exists {
		if err = u.checkOrphan(); err != nil {
			return err
		}
	} else {
		loaded, err := u.loaded()
		if err != nil {
			return err
		}
		if loaded {
			if err = u.launch("bootout", domain()+"/"+AgentLabel); err != nil {
				return err
			}
		}
		dir, err := directory(u.agents, false)
		if err != nil {
			return err
		}
		defer closeFile(dir)
		if err = unlink(dir, agent); err != nil {
			return err
		}
	}
	return unlink(d, binary)
}

func (u *User) Uninstall() error {
	removed := false
	err := u.locked(false, func(d *os.File) error {
		removed = true
		if err := u.remove(d); err != nil {
			return err
		}
		return unlink(d, statusFile)
	})
	if err == nil && !removed {
		// The state directory itself may have been deleted externally.
		return u.checkOrphan()
	}
	return err
}

func (u *User) Sync() error {
	return u.locked(false, func(d *os.File) error {
		c, err := u.rules()
		if err != nil || len(c.Rules) == 0 {
			return err
		}
		h, err := u.history()
		if err != nil {
			return err
		}
		h.JobError = ""
		if err = u.install(d); err != nil {
			h.JobError = err.Error()
		}
		return errors.Join(err, save(d, statusFile, h))
	})
}

type Installation struct {
	Count   int    `json:"count"`
	Pending bool   `json:"pending"`
	Error   string `json:"error"`
}

func (u *User) Installation() (s Installation) {
	err := u.locked(false, func(d *os.File) error {
		c, err := u.rules()
		if err != nil {
			return err
		}
		s.Count = len(c.Rules)
		exists, err := u.hasAgent()
		if err != nil {
			return err
		}
		if s.Count == 0 {
			if !exists {
				if err = u.checkOrphan(); err != nil {
					return err
				}
			}
			var st unix.Stat_t
			if exists || unix.Fstatat(int(d.Fd()), binary, &st, unix.AT_SYMLINK_NOFOLLOW) == nil {
				return errors.New("unused rotation installation; uninstall to finish cleanup")
			}
			return nil
		}
		s.Pending, err = u.syncBinary(d, false)
		if err != nil {
			return err
		}
		loaded, err := u.loaded()
		if err != nil {
			return err
		}
		if !exists || !loaded {
			return errors.New("rotation job is not loaded")
		}
		return nil
	})
	if err != nil {
		s.Error = err.Error()
	}
	return s
}
