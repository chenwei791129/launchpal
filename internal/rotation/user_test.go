package rotation

import (
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
	"howett.net/plist"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func fixture(t *testing.T) (*User, string, *bool) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	must(t, err)
	t.Setenv("HOME", home)
	u := NewUser()
	u.bundle = filepath.Join(home, "bundled")
	must(t, os.WriteFile(u.bundle, []byte("v1"), 0700))
	must(t, os.MkdirAll(u.agents, 0700))
	loaded := false
	u.launch = func(args ...string) error {
		switch args[0] {
		case "print":
			if !loaded {
				return errJobMissing
			}
		case "bootstrap":
			if loaded {
				t.Fatal("duplicate bootstrap")
			}
			loaded = true
		case "bootout":
			loaded = false
		default:
			t.Fatal(args)
		}
		return nil
	}
	return u, filepath.Join(home, "app.log"), &loaded
}

func service(t *testing.T, u *User, name, out, errPath string) {
	t.Helper()
	data, err := plist.Marshal(rule{name, out, errPath}, plist.XMLFormat)
	must(t, err)
	must(t, os.WriteFile(filepath.Join(u.agents, name+".plist"), data, 0600))
}

func TestSharedLifecycle(t *testing.T) {
	u, p, loaded := fixture(t)
	on, off := true, false
	for _, name := range []string{"a", "b", "c"} {
		service(t, u, name, p, p)
		if name != "c" {
			must(t, u.Reconcile(name, &on, false))
		}
	}
	if s := u.Status("c", "stderr"); s.Enabled || !s.Shared || s.State != "Pending" {
		t.Fatal(s)
	}
	if s := u.Installation(); !*loaded || s.Count != 2 || s.Error != "" || s.Pending {
		t.Fatal(s)
	}
	data := bytes.Repeat([]byte("text"), threshold/4)
	must(t, os.WriteFile(p, data, 0600))
	writer, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	must(t, err)
	defer closeFile(writer)
	must(t, u.Run())
	if s := u.Status("a", "stdout"); !s.Enabled || s.State != "Healthy" || s.LastRotation == "" || s.LastCheck == "" {
		t.Fatal(s)
	}
	_, err = writer.WriteString("after")
	must(t, err)
	if b, err := os.ReadFile(p); err != nil || string(b) != "after" {
		t.Fatal("writer lost its inode")
	}
	archives, err := filepath.Glob(p + ".launchpal-*.gz")
	must(t, err)
	if len(archives) != 1 {
		t.Fatal(archives)
	}
	f, err := os.Open(archives[0])
	must(t, err)
	defer closeFile(f)
	gz, err := gzip.NewReader(f)
	must(t, err)
	b, err := io.ReadAll(gz)
	must(t, err)
	must(t, gz.Close())
	if !bytes.Equal(b, data) {
		t.Fatal("incorrect snapshot")
	}
	must(t, u.Reconcile("a", &off, false))
	if !*loaded || !u.Status("a", "stdout").Shared {
		t.Fatal("shared rule removed too soon")
	}
	must(t, os.WriteFile(u.bundle, []byte("v2"), 0700))
	if !u.Installation().Pending {
		t.Fatal("missing update")
	}
	must(t, u.Sync())
	if u.Installation().Pending {
		t.Fatal("update not applied")
	}
	must(t, u.Reconcile("b", nil, true))
	if *loaded {
		t.Fatal("job still loaded")
	}
	for _, path := range []string{filepath.Join(u.root, binary), filepath.Join(u.root, configFile), filepath.Join(u.agents, agent)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Fatal(path)
		}
	}
	for _, path := range []string{p, archives[0]} {
		_, err := os.Stat(path)
		must(t, err)
	}
}

func TestStaleAndRestore(t *testing.T) {
	u, p, _ := fixture(t)
	service(t, u, "a", p, "")
	on := true
	must(t, u.Reconcile("a", &on, false))
	service(t, u, "a", p+"2", "")
	must(t, os.WriteFile(p, make([]byte, threshold), 0600))
	if u.Run() == nil || u.Status("a", "stdout").State != "Failed" {
		t.Fatal("stale path accepted")
	}
	st, err := os.Stat(p)
	must(t, err)
	if st.Size() != threshold {
		t.Fatal("stale log truncated")
	}
	must(t, u.Reconcile("a", nil, false))
	must(t, u.Run())
	if s := u.Status("a", "stdout"); !s.Enabled || s.State != "Healthy" {
		t.Fatal(s)
	}
	must(t, u.Uninstall())
	must(t, u.Uninstall())
	if u.Status("a", "stdout").Enabled {
		t.Fatal("uninstall retained preference")
	}
}

func TestUnsafePaths(t *testing.T) {
	u, p, _ := fixture(t)
	must(t, os.WriteFile(p, nil, 0600))
	must(t, os.Symlink(p, p+"link"))
	must(t, os.Symlink(u.home, p+"dir"))
	must(t, unix.Mkfifo(p+"pipe", 0600))
	for _, bad := range []string{"relative", "/Library/Logs/x", p + "/../x", p + "link", p + "dir/app.log", p + "pipe", u.agents, filepath.Join(u.root, "x")} {
		if u.validate(bad) == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	must(t, os.Chmod(p, 0400))
	if u.validate(p) == nil {
		t.Fatal("write denied")
	}
	must(t, os.Chmod(p, 0600))
	must(t, os.Link(p, p+"hard"))
	if u.validate(p) == nil {
		t.Fatal("hard link accepted")
	}
}

func TestFailureAndLock(t *testing.T) {
	u, p, _ := fixture(t)
	service(t, u, "a", p, "")
	must(t, os.Remove(u.bundle))
	on := true
	if u.Reconcile("a", &on, false) == nil {
		t.Fatal("missing rotator accepted")
	}
	if s := u.Status("a", "stdout"); s.Enabled || s.State != "Failed" {
		t.Fatal(s)
	}
	must(t, u.locked(false, func(*os.File) error {
		if err := u.Run(); !errors.Is(err, unix.EWOULDBLOCK) {
			t.Fatal(err)
		}
		return nil
	}))
	must(t, os.WriteFile(filepath.Join(u.root, configFile), []byte(`{"version":2}`), 0600))
	if err := u.Run(); err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatal(err)
	}
}

func TestBootstrapFailureAndRecovery(t *testing.T) {
	u, p, _ := fixture(t)
	service(t, u, "app", p, "")
	launch := u.launch
	u.launch = func(args ...string) error {
		if args[0] == "bootstrap" {
			return unix.EACCES
		}
		return launch(args...)
	}
	on := true
	if err := u.Reconcile("app", &on, false); !errors.Is(err, unix.EACCES) {
		t.Fatal(err)
	}
	if s := u.Status("app", "stdout"); s.State != "Failed" || s.Enabled {
		t.Fatal(s)
	}
	if i := u.Installation(); i.Count != 0 || i.Error != "" {
		t.Fatal(i)
	}
	u.launch = launch
	must(t, u.Reconcile("app", &on, false))
	if s := u.Status("app", "stdout"); !s.Enabled || s.State != "Pending" {
		t.Fatal(s)
	}
	data, err := os.ReadFile(filepath.Join(u.agents, agent))
	must(t, err)
	var job struct {
		Label            string
		StartInterval    int
		ProgramArguments []string
	}
	_, err = plist.Unmarshal(data, &job)
	must(t, err)
	if job.Label != AgentLabel || job.StartInterval != 3600 || len(job.ProgramArguments) != 1 || job.ProgramArguments[0] != filepath.Join(u.root, binary) {
		t.Fatal(job)
	}
}

func TestStatusKeepsPreferenceOnFailure(t *testing.T) {
	u, p, loaded := fixture(t)
	service(t, u, "app", p, "")
	on := true
	must(t, u.Reconcile("app", &on, false))
	assertFailed := func() {
		t.Helper()
		if s := u.Status("app", "stdout"); !s.Enabled || s.State != "Failed" || s.Error == "" {
			t.Fatal(s)
		}
	}
	*loaded = false
	assertFailed()
	*loaded = true
	must(t, os.Remove(u.bundle))
	if u.Sync() == nil {
		t.Fatal("missing bundle")
	}
	assertFailed()
	must(t, os.WriteFile(u.bundle, []byte("v2"), 0700))
	must(t, u.Sync())
	service(t, u, "app", p+".changed", "")
	assertFailed()
	must(t, os.Remove(filepath.Join(u.agents, "app.plist")))
	assertFailed()
}

func TestDisabledIneligibleService(t *testing.T) {
	u, p, _ := fixture(t)
	service(t, u, "other", p, "")
	on := true
	must(t, u.Reconcile("other", &on, false))
	must(t, os.Symlink("other.plist", filepath.Join(u.agents, "alias.plist")))
	for _, name := range []string{"alias", AgentLabel, "missing"} {
		if s := u.Status(name, "stdout"); s.Enabled || s.Shared || s.State != "Disabled" || s.Error != "" {
			t.Fatal(name, s)
		}
	}
}

func TestUninstallMissingPlistRefusesLoadedJob(t *testing.T) {
	u, p, loaded := fixture(t)
	service(t, u, "app", p, "")
	on := true
	must(t, u.Reconcile("app", &on, false))
	must(t, os.Remove(filepath.Join(u.agents, agent)))
	for range 2 {
		if err := u.Uninstall(); err == nil || !strings.Contains(err.Error(), "log out") || !*loaded {
			t.Fatal(err, *loaded)
		}
		if _, err := os.Stat(filepath.Join(u.root, configFile)); !os.IsNotExist(err) {
			t.Fatal("rules not disarmed")
		}
		must(t, os.RemoveAll(u.root))
	}
	*loaded = false
	must(t, u.Uninstall())
}

func TestLaunchctlMissingJob(t *testing.T) {
	exit := exec.Command("/bin/sh", "-c", "exit 113").Run()
	if err := launchctlResult("print", nil, exit, nil); !errors.Is(err, errJobMissing) {
		t.Fatal(err)
	}
	if err := launchctlResult("bootstrap", nil, exit, nil); !errors.Is(err, exit) {
		t.Fatal(err)
	}
	if err := launchctlResult("print", nil, exit, context.DeadlineExceeded); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
}

func TestJobQueryFailureAndUninstallRetry(t *testing.T) {
	for _, cause := range []error{context.DeadlineExceeded, unix.EACCES, os.ErrNotExist} {
		t.Run(cause.Error(), func(t *testing.T) {
			u, p, loaded := fixture(t)
			service(t, u, "app", p, "")
			on := true
			must(t, u.Reconcile("app", &on, false))
			launch := u.launch
			u.launch = func(args ...string) error {
				if args[0] != "print" {
					t.Fatal(args)
				}
				return cause
			}
			if s := u.Status("app", "stdout"); s.State != "Failed" || !strings.Contains(s.Error, cause.Error()) {
				t.Fatal(s)
			}
			if i := u.Installation(); !strings.Contains(i.Error, cause.Error()) {
				t.Fatal(i)
			}
			if err := u.Sync(); !errors.Is(err, cause) {
				t.Fatal(err)
			}
			if err := u.Uninstall(); !errors.Is(err, cause) {
				t.Fatal(err)
			}
			if _, err := os.Stat(filepath.Join(u.root, configFile)); !os.IsNotExist(err) {
				t.Fatal("rules not disarmed")
			}
			files := []string{filepath.Join(u.agents, agent), filepath.Join(u.root, binary)}
			for _, path := range files {
				_, err := os.Stat(path)
				must(t, err)
			}
			u.launch = launch
			must(t, u.Uninstall())
			if *loaded {
				t.Fatal("job still loaded")
			}
			for _, path := range files {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatal(path, err)
				}
			}
		})
	}
}

func TestUnknownJobAfterBootstrap(t *testing.T) {
	u, p, loaded := fixture(t)
	service(t, u, "app", p, "")
	launch := u.launch
	fail := true
	u.launch = func(args ...string) error {
		if args[0] == "print" && *loaded && fail {
			fail = false
			return context.DeadlineExceeded
		}
		return launch(args...)
	}
	on := true
	if err := u.Reconcile("app", &on, false); !errors.Is(err, context.DeadlineExceeded) || !*loaded {
		t.Fatal(err, *loaded)
	}
	if s := u.Status("app", "stdout"); s.Enabled || !strings.Contains(s.Error, context.DeadlineExceeded.Error()) {
		t.Fatal(s)
	}
	must(t, u.Reconcile("app", &on, false))
	if s := u.Status("app", "stdout"); !s.Enabled || s.Error != "" {
		t.Fatal(s)
	}
}

func TestOrphanQueryFailure(t *testing.T) {
	u, p, _ := fixture(t)
	service(t, u, "app", p, "")
	on := true
	must(t, u.Reconcile("app", &on, false))
	must(t, os.Remove(filepath.Join(u.agents, agent)))
	u.launch = func(...string) error { return unix.EACCES }
	if err := u.Uninstall(); !errors.Is(err, unix.EACCES) {
		t.Fatal(err)
	}
	_, err := os.Stat(filepath.Join(u.root, binary))
	must(t, err)
	must(t, os.RemoveAll(u.root))
	if err := u.Uninstall(); !errors.Is(err, unix.EACCES) {
		t.Fatal(err)
	}
}
