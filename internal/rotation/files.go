// Package rotation implements inode-preserving log rotation and its per-user job.
package rotation

import (
	"crypto/rand"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

// For descriptors with no buffered writes; publication checks Close separately.
func closeFile(f *os.File) { _ = f.Close() }

// Walk from / with no-follow on every component. Keep the parent pinned
// throughout archive creation, publication and cleanup.
func directory(path string, create bool) (*os.File, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return nil, fmt.Errorf("expected a clean absolute directory: %q", path)
	}
	dir, err := os.Open("/")
	if err != nil {
		return nil, err
	}
	for _, part := range strings.Split(strings.TrimPrefix(path, "/"), "/") {
		if part == "" {
			continue
		}
		fd := int(dir.Fd())
		flags := unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
		next, e := unix.Openat(fd, part, flags, 0)
		if create && errors.Is(e, unix.ENOENT) {
			if e = unix.Mkdirat(fd, part, 0700); e == nil || errors.Is(e, unix.EEXIST) {
				next, e = unix.Openat(fd, part, flags, 0)
			}
		}
		_ = dir.Close()
		if e != nil {
			return nil, fmt.Errorf("open directory %s: %w", path, e)
		}
		dir = os.NewFile(uintptr(next), part)
	}
	return dir, nil
}

func trusted(dir *os.File) error {
	st, err := dir.Stat()
	if err != nil {
		return err
	}
	if int(st.Sys().(*syscall.Stat_t).Uid) != os.Geteuid() || st.Mode().Perm()&0022 != 0 {
		return fmt.Errorf("directory must belong to you and not be group/world writable: %s", dir.Name())
	}
	return nil
}

func checkFile(f *os.File) (os.FileInfo, error) {
	st, err := f.Stat()
	if err != nil {
		return nil, err
	}
	s := st.Sys().(*syscall.Stat_t)
	if !st.Mode().IsRegular() || s.Nlink != 1 || int(s.Uid) != os.Geteuid() {
		return nil, fmt.Errorf("expected a user-owned regular file with one link: %s", f.Name())
	}
	return st, nil
}

func openAt(dir *os.File, name string, flags int) (*os.File, error) {
	if !filepath.IsLocal(name) || name != filepath.Base(name) {
		return nil, errors.New("invalid filename")
	}
	// Do not even open a known device or FIFO. The descriptor check below
	// remains authoritative if another process changes the entry.
	if flags&unix.O_CREAT == 0 {
		var st unix.Stat_t
		if err := unix.Fstatat(int(dir.Fd()), name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
			return nil, fmt.Errorf("stat %s: %w", name, err)
		}
		if st.Mode&unix.S_IFMT != unix.S_IFREG {
			return nil, fmt.Errorf("not a regular file: %s", name)
		}
	}
	fd, err := unix.Openat(int(dir.Fd()), name, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", name, err)
	}
	f := os.NewFile(uintptr(fd), name)
	if _, err = checkFile(f); err != nil {
		_ = f.Close()
		return nil, err
	}
	return f, nil
}

func openFile(path string) (*os.File, error) {
	d, err := directory(filepath.Dir(path), false)
	if err != nil {
		return nil, err
	}
	defer closeFile(d)
	return openAt(d, filepath.Base(path), unix.O_RDONLY)
}

func readFile(path string) ([]byte, error) {
	f, err := openFile(path)
	if err != nil {
		return nil, err
	}
	defer closeFile(f)
	return readLimited(f)
}

// publish never replaces an archive. Config and executable updates use rename.
func publish(dir *os.File, name string, mode os.FileMode, exclusive bool, write func(*os.File) error) error {
	fd := int(dir.Fd())
	temp := ".launchpal-" + rand.Text() + ".tmp"
	f, err := openAt(dir, temp, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL)
	if err != nil {
		return err
	}
	defer func() { _ = unix.Unlinkat(fd, temp, 0) }()
	if err = write(f); err == nil {
		err = f.Chmod(mode)
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	if exclusive {
		err = renameExclusive(fd, temp, name)
	} else {
		err = unix.Renameat(fd, temp, fd, name)
	}
	if err != nil {
		return err
	}
	return dir.Sync()
}
