package rotation

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

type writeFunc func([]byte) (int, error)

func (f writeFunc) Write(b []byte) (int, error) { return f(b) }

func TestSnapshotUnderLoad(t *testing.T) {
	for _, tc := range []string{"catch up", "pass limit", "byte limit", "shrink", "disk full"} {
		t.Run(tc, func(t *testing.T) {
			_, p, _ := fixture(t)
			must(t, os.WriteFile(p, []byte("first"), 0600))
			src, err := os.Open(p)
			must(t, err)
			defer closeFile(src)
			st, err := src.Stat()
			must(t, err)
			writer, err := os.OpenFile(p, os.O_WRONLY|os.O_APPEND, 0)
			must(t, err)
			defer closeFile(writer)
			var dst bytes.Buffer
			writes := 0
			// Schedule a writer between the initial stat and each catch-up stat.
			output := writeFunc(func(b []byte) (int, error) {
				writes++
				switch tc {
				case "disk full":
					return 0, unix.ENOSPC
				case "shrink":
					must(t, writer.Truncate(0))
				case "byte limit":
					must(t, writer.Truncate(st.Size()+tailLimit+1))
				default:
					if writes == 1 || tc == "pass limit" {
						_, err := writer.WriteString("tail")
						must(t, err)
					}
				}
				return dst.Write(b)
			})
			_, err = snapshot(src, output, st)
			if tc == "catch up" {
				must(t, err)
				if dst.String() != "firsttail" {
					t.Fatal(dst.String())
				}
			} else if err == nil || writes > 1+tailPasses {
				t.Fatalf("writes=%d err=%v", writes, err)
			}
			if tc == "disk full" && !errors.Is(err, unix.ENOSPC) {
				t.Fatal(err)
			}
		})
	}
}

func TestArchiveBeforeTruncate(t *testing.T) {
	for _, tc := range []string{"collision", "read only", "substitution", "late append", "archive replacement", "stale plist"} {
		t.Run(tc, func(t *testing.T) {
			u, p, _ := fixture(t)
			must(t, os.WriteFile(p, []byte("original"), 0600))
			dir, err := directory(u.home, false)
			must(t, err)
			defer closeFile(dir)
			flags := os.O_RDWR
			if tc == "read only" {
				flags = os.O_RDONLY
			}
			src, err := os.OpenFile(p, flags, 0)
			must(t, err)
			defer closeFile(src)
			st, err := src.Stat()
			must(t, err)
			now := time.Now().UTC()
			dest := p + ".launchpal-" + now.Format(stamp) + ".gz"
			if tc == "collision" {
				must(t, os.WriteFile(dest, []byte("foreign"), 0600))
			}
			err = archive(dir, src, st, p, now, func() error {
				switch tc {
				case "stale plist":
					return errors.New("service removed")
				case "substitution":
					must(t, os.Rename(p, p+".old"))
					must(t, os.WriteFile(p, []byte("larger replacement"), 0600))
				case "archive replacement":
					must(t, os.Rename(dest, dest+".old"))
					must(t, os.WriteFile(dest, []byte("foreign"), 0600))
					fallthrough
				case "late append":
					_, err := src.WriteString("extra")
					must(t, err)
				}
				return nil
			})
			if err == nil {
				t.Fatal("unexpected success")
			}
			b, err := os.ReadFile(dest)
			if tc == "late append" {
				if !os.IsNotExist(err) {
					t.Fatal("late append left a duplicate archive")
				}
			} else {
				must(t, err)
				if (tc == "collision" || tc == "archive replacement") && string(b) != "foreign" {
					t.Fatal("overwritten")
				}
			}
			if _, err = src.Seek(0, 0); err != nil {
				t.Fatal(err)
			}
			b, err = io.ReadAll(src)
			must(t, err)
			if !strings.HasPrefix(string(b), "original") {
				t.Fatal("lost source")
			}
			if tc == "substitution" {
				b, err = os.ReadFile(p)
				must(t, err)
				if string(b) != "larger replacement" {
					t.Fatal("lost replacement")
				}
			}
		})
	}
}

func archiveLog(t *testing.T, dir *os.File, path string, when time.Time) {
	t.Helper()
	must(t, os.WriteFile(path, []byte("log"), 0600))
	src, err := os.OpenFile(path, os.O_RDWR, 0)
	must(t, err)
	defer closeFile(src)
	st, err := src.Stat()
	must(t, err)
	must(t, archive(dir, src, st, path, when, func() error { return nil }))
}

func TestRetentionRetriesOnlyOwnedArchives(t *testing.T) {
	u, p, _ := fixture(t)
	dir, err := directory(u.home, false)
	must(t, err)
	defer closeFile(dir)
	now := time.Now().UTC()
	// Simulate failed cleanup leaving more than five archives behind.
	for i := range keep + 2 {
		archiveLog(t, dir, p, now.Add(time.Duration(i)*time.Hour))
	}
	foreign := p + ".launchpal-20000101T000000Z.gz"
	must(t, os.WriteFile(foreign, nil, 0600))
	must(t, os.Symlink(p, p+".launchpal-20010101T000000Z.gz"))
	rotated, err := check(p, now, func() error { return nil })
	must(t, err)
	if rotated {
		t.Fatal("rotated empty file")
	}
	files, err := filepath.Glob(p + ".launchpal-*.gz")
	must(t, err)
	if len(files) != keep+2 || files[0] != foreign || files[2] != p+".launchpal-"+now.Add(2*time.Hour).Format(stamp)+".gz" {
		t.Fatal(files)
	}
}

func TestFailedPublishLeavesNoTemporaryFile(t *testing.T) {
	u, _, _ := fixture(t)
	d, err := directory(u.home, false)
	must(t, err)
	defer closeFile(d)
	err = publish(d, "out", 0600, true, func(f *os.File) error {
		_, err := f.WriteString("partial")
		must(t, err)
		return unix.ENOSPC
	})
	if !errors.Is(err, unix.ENOSPC) {
		t.Fatal(err)
	}
	names, err := d.Readdirnames(-1)
	must(t, err)
	for _, name := range names {
		if name == "out" || strings.HasSuffix(name, ".tmp") {
			t.Fatal(name)
		}
	}
}

func TestRepeatedLateAppendsPreserveHistory(t *testing.T) {
	u, p, _ := fixture(t)
	dir, err := directory(u.home, false)
	must(t, err)
	defer closeFile(dir)
	now := time.Now().UTC()
	var history []string
	for i := range keep {
		when := now.Add(time.Duration(i-keep) * time.Hour)
		archiveLog(t, dir, p, when)
		history = append(history, p+".launchpal-"+when.Format(stamp)+".gz")
	}
	must(t, os.WriteFile(p, make([]byte, threshold), 0600))
	writer, err := os.OpenFile(p, os.O_APPEND|os.O_WRONLY, 0)
	must(t, err)
	defer closeFile(writer)
	for i := range 3 {
		rotated, err := check(p, now.Add(time.Duration(i)*time.Hour), func() error {
			_, err := writer.WriteString("!")
			return err
		})
		if rotated || !errors.Is(err, errGrew) {
			t.Fatalf("rotated=%v err=%v", rotated, err)
		}
		files, err := filepath.Glob(p + ".launchpal-*.gz")
		must(t, err)
		if !slices.Equal(files, history) {
			t.Fatal(files)
		}
		st, err := os.Stat(p)
		must(t, err)
		if st.Size() != int64(threshold+i+1) {
			t.Fatal("lost live data")
		}
	}
}
