package rotation

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"
)

const (
	threshold  = 10 << 20
	tailLimit  = 4 << 20
	tailPasses = 3
	keep       = 5
	stamp      = "20060102T150405Z"
	marker     = "user.launchpal.archive"
)

// Only accept append growth. CopyN never chases EOF, even on the first pass.
func snapshot(src *os.File, dst io.Writer, initial os.FileInfo) (os.FileInfo, error) {
	prev := initial
	var copied int64
	for pass := 0; ; pass++ {
		if _, err := io.CopyN(dst, src, prev.Size()-copied); err != nil {
			return nil, err
		}
		copied = prev.Size()
		st, err := checkFile(src)
		if err != nil {
			return nil, err
		}
		if st.Size() == copied && st.ModTime().Equal(prev.ModTime()) {
			return st, nil
		}
		if st.Size() <= copied || pass >= tailPasses || st.Size()-initial.Size() > tailLimit {
			return nil, errors.New("log changed or exceeded the tail catch-up limit")
		}
		prev = st
	}
}

var errGrew = errors.New("file grew during rotation")

func verify(path string, want os.FileInfo) error {
	f, err := openFile(path)
	if err != nil {
		return err
	}
	defer closeFile(f)
	return verifyFile(f, want)
}

func verifyFile(f *os.File, want os.FileInfo) error {
	got, err := checkFile(f)
	if err != nil {
		return err
	}
	if os.SameFile(got, want) && got.Size() > want.Size() {
		return errGrew
	}
	if !os.SameFile(got, want) || got.Size() != want.Size() || !got.ModTime().Equal(want.ModTime()) {
		return errors.New("file changed during rotation")
	}
	return nil
}

// Only discard our own just-published copy, never a replacement.
func discardDuplicate(dir *os.File, name string, compressed os.FileInfo) error {
	f, err := openAt(dir, name, unix.O_RDONLY)
	if err != nil {
		return err
	}
	defer closeFile(f)
	if err = verifyFile(f, compressed); err != nil {
		return err
	}
	return unix.Unlinkat(int(dir.Fd()), name, 0)
}

func archive(dir, src *os.File, initial os.FileInfo, path string, now time.Time, revalidate func() error) error {
	name := filepath.Base(path) + ".launchpal-" + now.UTC().Format(stamp) + ".gz"
	var final, compressed os.FileInfo
	err := publish(dir, name, 0600, true, func(out *os.File) error {
		gz := gzip.NewWriter(out)
		var err error
		final, err = snapshot(src, gz, initial)
		if err != nil {
			return err
		}
		if err = gz.Close(); err != nil {
			return err
		}
		if err = unix.Fsetxattr(int(out.Fd()), marker, []byte(name), 0); err != nil {
			return err
		}
		compressed, err = checkFile(out)
		return err
	})
	if err != nil {
		return err
	}
	// A crash or failure here can leave duplicates, never a truncated log
	// without a complete archive. Never replay a pending truncate on recovery.
	if err = verify(filepath.Join(filepath.Dir(path), name), compressed); err != nil {
		return err
	}
	if err = revalidate(); err != nil {
		return err
	}
	if err = verify(path, final); err != nil {
		// A late append leaves the snapshot in the live log. Do not let
		// repeated retries displace earlier successful archives.
		if errors.Is(err, errGrew) {
			return errors.Join(err, discardDuplicate(dir, name, compressed))
		}
		return err
	}
	return src.Truncate(0)
}

// A matching name alone is not proof of ownership. Only consider marked,
// single-link archives with the exact UTC suffix, never globs or symlinks.
func owned(dir *os.File, name, prefix string) bool {
	rest, hasPrefix := strings.CutPrefix(name, prefix)
	timestamp, hasSuffix := strings.CutSuffix(rest, ".gz")
	if !hasPrefix || !hasSuffix || len(timestamp) != len(stamp) {
		return false
	}
	if _, err := time.Parse(stamp, timestamp); err != nil {
		return false
	}
	f, err := openAt(dir, name, unix.O_RDONLY)
	if err != nil {
		return false
	}
	defer closeFile(f)
	buf := make([]byte, len(name))
	n, err := unix.Fgetxattr(int(f.Fd()), marker, buf)
	return err == nil && n == len(name) && string(buf) == name
}

func prune(dir *os.File, base string) error {
	// Keep at most five candidates and one directory batch in memory.
	newest := make([]string, 0, keep+1)
	prefix := base + ".launchpal-"
	for {
		names, err := dir.Readdirnames(128)
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		for _, name := range names {
			if !owned(dir, name, prefix) {
				continue
			}
			newest = append(newest, name)
			slices.Sort(newest)
			if len(newest) <= keep {
				continue
			}
			oldest := newest[0]
			newest = slices.Delete(newest, 0, 1)
			if !owned(dir, oldest, prefix) {
				continue
			}
			if err := unix.Unlinkat(int(dir.Fd()), oldest, 0); err != nil {
				return fmt.Errorf("archive cleanup: %w", err)
			}
		}
	}
}

func check(path string, now time.Time, revalidate func() error) (rotated bool, err error) {
	d, err := directory(filepath.Dir(path), false)
	if err != nil {
		return false, err
	}
	defer closeFile(d)
	if err = trusted(d); err != nil {
		return false, err
	}
	base := filepath.Base(path)
	src, err := openAt(d, base, unix.O_RDWR)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			err = prune(d, base)
		}
		return false, err
	}
	defer closeFile(src)
	initial, err := checkFile(src)
	if err != nil {
		return false, err
	}
	if initial.Size() >= threshold {
		if err = archive(d, src, initial, path, now, revalidate); err != nil {
			return false, err
		}
		rotated = true
	}
	return rotated, prune(d, base)
}
