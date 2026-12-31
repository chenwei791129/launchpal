package rotation

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
	"howett.net/plist"
)

const (
	configFile = "rules.json"
	statusFile = "status.json"
	version    = 1
)

// Absence is an opt-out. Store routing name, plist label and both streams;
// an external edit must never silently authorize a different destination.
type rule struct {
	Label  string `json:"label" plist:"Label"`
	Stdout string `json:"stdout" plist:"StandardOutPath"`
	Stderr string `json:"stderr" plist:"StandardErrorPath"`
}

func (r rule) paths() []string {
	out := []string{}
	for _, p := range []string{r.Stdout, r.Stderr} {
		if p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

type config struct {
	Version int             `json:"version"`
	Rules   map[string]rule `json:"rules"`
}

func (c config) references(path string) bool {
	for _, r := range c.Rules {
		if slices.Contains(r.paths(), path) {
			return true
		}
	}
	return false
}

type Check struct {
	LastCheck    string `json:"lastCheck"`
	LastRotation string `json:"lastRotation"`
	Error        string `json:"error"`
}
type history struct {
	Version  int               `json:"version"`
	Checks   map[string]Check  `json:"checks"`
	Setup    map[string]string `json:"setup"`
	JobError string            `json:"jobError"`
}

type User struct {
	home, root, agents, bundle string
	launch                     func(...string) error
}

func NewUser() *User {
	home, _ := os.UserHomeDir()
	exe, _ := os.Executable()
	return &User{
		home:   home,
		root:   filepath.Join(home, "Library", "Application Support", "LaunchPal", "rotation"),
		agents: filepath.Join(home, "Library", "LaunchAgents"),
		bundle: filepath.Join(filepath.Dir(exe), binary),
		launch: launchctl,
	}
}

func readLimited(f *os.File) ([]byte, error) {
	const limit = 16 << 20
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if len(b) > limit {
		return nil, errors.New("file exceeds 16 MB")
	}
	return b, err
}

func (u *User) current(name string) (rule, error) {
	var r rule
	if !filepath.IsLocal(name) || filepath.Base(name) != name || strings.EqualFold(name, AgentLabel) {
		return r, errors.New("invalid service name")
	}
	b, err := readFile(filepath.Join(u.agents, name+".plist"))
	if err != nil {
		return r, err
	}
	if _, err = plist.Unmarshal(b, &r); err != nil {
		return r, err
	}
	if r.Label == "" || r.Label == AgentLabel {
		return r, errors.New("invalid service label")
	}
	return r, nil
}

// Keep User and future protected System destinations disjoint. No tilde
// expansion or lexical cleaning here: launchd sees the literal plist value.
func (u *User) validate(path string) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || !strings.HasPrefix(path, u.home+"/") {
		return errors.New("rotation requires an absolute path inside your home directory")
	}
	rel := strings.ToLower(strings.TrimPrefix(path, u.home+"/"))
	if strings.HasPrefix(rel, "library/application support/launchpal/") || strings.HasPrefix(rel, ".launchpal/") || strings.HasPrefix(rel, "library/launchagents/") || strings.Contains(filepath.Base(rel), ".launchpal-") {
		return errors.New("reserved rotation path")
	}
	d, err := directory(filepath.Dir(path), false)
	if err != nil {
		return err
	}
	defer closeFile(d)
	if err = trusted(d); err != nil {
		return err
	}
	f, err := openAt(d, filepath.Base(path), unix.O_RDWR)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return f.Close()
}

func (u *User) matches(name string, want rule) error {
	got, err := u.current(name)
	if err != nil {
		return err
	}
	if got != want {
		return errors.New("service log paths or label changed; save the service again")
	}
	return nil
}

func (u *User) load(name string, dst any) error {
	b, err := readFile(filepath.Join(u.root, name))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var header struct {
		Version int `json:"version"`
	}
	if err = json.Unmarshal(b, &header); err != nil {
		return err
	}
	if header.Version != version {
		return errors.New("invalid or unsupported rotation data")
	}
	return json.Unmarshal(b, dst)
}

func (u *User) rules() (config, error) {
	c := config{version, map[string]rule{}}
	err := u.load(configFile, &c)
	if err == nil && c.Rules == nil {
		err = errors.New("invalid or unsupported rotation rules")
	}
	return c, err
}

func (u *User) history() (history, error) {
	h := history{version, map[string]Check{}, map[string]string{}, ""}
	err := u.load(statusFile, &h)
	if err == nil && (h.Checks == nil || h.Setup == nil) {
		err = errors.New("invalid or unsupported rotation status")
	}
	return h, err
}

func save(d *os.File, name string, data any) error {
	return publish(d, name, 0600, false, func(f *os.File) error { return json.NewEncoder(f).Encode(data) })
}

// Lock the stable directory, not a renamed config inode. The CLI skips
// overlap; GUI changes serialize with checks and one another.
func (u *User) locked(create bool, fn func(*os.File) error) error {
	return u.withLock(create, unix.LOCK_EX, fn)
}

func (u *User) withLock(create bool, flags int, fn func(*os.File) error) error {
	if os.Geteuid() == 0 || !filepath.IsAbs(u.home) || u.home == "/" {
		return errors.New("rotation requires a non-root user home")
	}
	d, err := directory(u.root, create)
	if !create && errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer closeFile(d)
	if err = trusted(d); err != nil {
		return err
	}
	if err = unix.Flock(int(d.Fd()), flags); err != nil {
		return err
	}
	return fn(d)
}

func (u *User) prepare(name string, d *os.File) (rule, error) {
	r, err := u.current(name)
	if err != nil || len(r.paths()) == 0 {
		return r, err
	}
	for _, p := range r.paths() {
		if err = u.validate(p); err != nil {
			return rule{}, err
		}
	}
	return r, u.install(d)
}

// Reconcile is called only after successful service mutations. nil preserves
// an existing preference, including on restore. Deletion never touches logs.
func (u *User) Reconcile(name string, enabled *bool, deleted bool) error {
	return u.locked(enabled != nil && *enabled, func(d *os.File) error {
		c, err := u.rules()
		if err != nil {
			return err
		}
		h, err := u.history()
		if err != nil {
			return err
		}
		previous, had := c.Rules[name]
		wanted := had
		if enabled != nil {
			wanted = *enabled
		}
		if deleted {
			wanted = false
		}
		if !wanted && !had && h.Setup[name] == "" {
			return nil
		}
		delete(c.Rules, name)
		delete(h.Setup, name)
		var setup error
		if wanted {
			var r rule
			r, setup = u.prepare(name, d)
			if setup == nil && len(r.paths()) > 0 {
				c.Rules[name] = r
				h.JobError = ""
			}
		}
		// Drop history only after the last reference goes away.
		for _, path := range previous.paths() {
			if !c.references(path) {
				delete(h.Checks, path)
			}
		}
		if setup != nil {
			h.Setup[name] = setup.Error()
		}
		if len(c.Rules) == 0 {
			if errors.Is(setup, errJobQuery) {
				// Leave the job intact for an explicit retry when its state is unknown.
				err = disarm(d)
			} else if had || setup != nil {
				err = u.remove(d)
			}
		} else {
			err = save(d, configFile, c)
			if err != nil && !had && len(c.Rules) == 1 {
				err = errors.Join(err, u.remove(d))
			}
		}
		if err != nil {
			h.Setup[name] = err.Error()
		}
		return errors.Join(setup, err, save(d, statusFile, h))
	})
}

// Run checks each distinct file once. Only matching references can authorize
// a check; verify again just before truncation.
func (u *User) Run() error {
	return u.withLock(false, unix.LOCK_EX|unix.LOCK_NB, func(d *os.File) error {
		c, err := u.rules()
		if err != nil || len(c.Rules) == 0 {
			return err
		}
		h, err := u.history()
		if err != nil {
			return err
		}
		refs := map[string][]string{}
		for name, r := range c.Rules {
			for _, p := range r.paths() {
				refs[p] = append(refs[p], name)
			}
		}
		var failures []error
		for path, names := range refs {
			verifyRule := func() error {
				for _, name := range names {
					if u.matches(name, c.Rules[name]) == nil {
						return u.validate(path)
					}
				}
				return fmt.Errorf("no matching service plist for %s", path)
			}
			now := time.Now().UTC()
			record := h.Checks[path]
			record.LastCheck = now.Format(time.RFC3339)
			record.Error = ""
			var rotated bool
			if err = verifyRule(); err == nil {
				rotated, err = check(path, now, verifyRule)
			}
			if rotated {
				record.LastRotation = record.LastCheck
			}
			if err != nil {
				record.Error = err.Error()
				failures = append(failures, err)
			}
			h.Checks[path] = record
		}
		return errors.Join(append(failures, save(d, statusFile, h))...)
	})
}
