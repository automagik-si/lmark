package record

import (
	"archive/tar"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"automagik.si/lmark/internal/taskmanifest"
)

const Cadence = 600 * time.Second

// SampleClock pairs build-host UTC with CLOCK_MONOTONIC. The monotonic value is
// a decimal string because nanoseconds since boot can exceed JSON's safe integer range.
func SampleClock() (time.Time, Clock) {
	now := time.Now()
	var ts syscall.Timespec
	_, _, err := syscall.Syscall(syscall.SYS_CLOCK_GETTIME, 1, uintptr(unsafe.Pointer(&ts)), 0)
	clock := Clock{UTC: now.UTC()}
	if err == 0 {
		clock.MonoNS = strconv.FormatInt(ts.Nano(), 10)
	}
	return now, clock
}

func clockDelta(from, to Clock) (time.Duration, bool) {
	a, ea := strconv.ParseInt(from.MonoNS, 10, 64)
	b, eb := strconv.ParseInt(to.MonoNS, 10, 64)
	diff := time.Duration(b - a)
	wall := to.UTC.Sub(from.UTC)
	return diff, ea == nil && eb == nil && diff >= 0 && wall-diff < 100*time.Millisecond && diff-wall < 100*time.Millisecond
}

type treeEntry struct {
	Mode          fs.FileMode
	Device, Inode uint64
	Size          int64
	Mtime, Ctime  syscall.Timespec
	Target, Hash  string
}

type tree map[string]treeEntry

type stagedSnapshot struct {
	shot Snapshot
	path string
	tree tree
}

func excluded(name string) bool {
	switch name {
	case "node_modules", ".git", ".hg", ".svn", ".bzr", ".omp":
		return true
	}
	return false
}

// view walks the file tree through a confined handle. The optional copy is an
// uncompressed tar of the exact hashed bytes. The second walk hashes again.
func view(root *os.Root, w *tar.Writer, watch func(string) error) (tree, error) {
	result := make(tree)
	err := fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name != "." && excluded(filepath.Base(name)) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() && watch != nil {
			if err := watch(name); err != nil {
				return err
			}
		}
		info, err := root.Lstat(name)
		if err != nil {
			return err
		}
		stat := info.Sys().(*syscall.Stat_t)
		e := treeEntry{Mode: info.Mode(), Device: uint64(stat.Dev), Inode: stat.Ino, Size: info.Size(), Mtime: stat.Mtim, Ctime: stat.Ctim}
		if info.Mode()&fs.ModeSymlink != 0 {
			e.Target, err = root.Readlink(name)
			if err != nil {
				return err
			}
		} else if !info.IsDir() && !info.Mode().IsRegular() {
			return errors.New("unsupported workspace file type")
		}
		if w != nil {
			h, err := tar.FileInfoHeader(info, e.Target)
			if err != nil {
				return err
			}
			h.Name = name
			if info.IsDir() {
				h.Name += "/"
			}
			h.Uid, h.Gid, h.Uname, h.Gname = 0, 0, "", ""
			h.Mode &= 0o777
			h.ModTime = time.Unix(0, 0)
			if err := w.WriteHeader(h); err != nil {
				return err
			}
		}
		if info.Mode().IsRegular() {
			f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NONBLOCK, 0)
			if err != nil {
				return err
			}
			opened, err := f.Stat()
			if err != nil || !os.SameFile(info, opened) || !opened.Mode().IsRegular() {
				f.Close()
				return errors.New("workspace entry changed while being opened")
			}
			var input io.Reader = f
			if w != nil {
				input = io.TeeReader(f, w)
			}
			hash, n, err := hashReader(input)
			if err := errors.Join(err, f.Close()); err != nil || n != info.Size() {
				return errors.New("workspace entry changed while being read")
			}
			e.Hash = hash
		}
		result[name] = e
		return nil
	})
	return result, err
}

func verifyLinks(entries tree) error {
	for name, e := range entries {
		if e.Mode&fs.ModeSymlink == 0 {
			continue
		}
		stack := strings.Split(filepath.Dir(name), "/")
		if len(stack) == 1 && stack[0] == "." {
			stack = nil
		}
		target := e.Target
		if filepath.IsAbs(target) {
			return errors.New("workspace link is absolute")
		}
		todo := strings.Split(target, "/")
		links := 0
		for len(todo) > 0 {
			part := todo[0]
			todo = todo[1:]
			switch part {
			case "", ".":
			case "..":
				if len(stack) == 0 {
					return errors.New("workspace link escapes the archived tree")
				}
				stack = stack[:len(stack)-1]
			default:
				if excluded(part) {
					return errors.New("workspace link targets an excluded path")
				}
				stack = append(stack, part)
				if next := entries[strings.Join(stack, "/")]; next.Mode&fs.ModeSymlink != 0 {
					links++
					if links > 40 || filepath.IsAbs(next.Target) {
						return errors.New("workspace link is cyclic or escapes the archived tree")
					}
					stack = stack[:len(stack)-1]
					todo = append(strings.Split(next.Target, "/"), todo...)
				}
			}
		}
	}
	return nil
}

type copyWatch struct {
	fd int
}

func watchCopy() (*copyWatch, error) {
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if err != nil {
		return nil, err
	}
	return &copyWatch{fd}, nil
}

const copyMask = syscall.IN_CREATE | syscall.IN_DELETE | syscall.IN_MOVED_FROM | syscall.IN_MOVED_TO |
	syscall.IN_ATTRIB | syscall.IN_MODIFY | syscall.IN_CLOSE_WRITE | syscall.IN_DELETE_SELF |
	syscall.IN_MOVE_SELF | syscall.IN_DONT_FOLLOW | syscall.IN_ONLYDIR

func (w *copyWatch) check() error {
	buf := make([]byte, 64<<10)
	for {
		n, err := syscall.Read(w.fd, buf)
		switch {
		case errors.Is(err, syscall.EAGAIN):
			return nil
		case errors.Is(err, syscall.EINTR):
			continue
		case err != nil || n == 0:
			return errors.New("workspace change monitor unreadable")
		}
		for off := 0; off+syscall.SizeofInotifyEvent <= n; {
			ev := (*syscall.InotifyEvent)(unsafe.Pointer(&buf[off]))
			end := off + syscall.SizeofInotifyEvent + int(ev.Len)
			if end > n {
				return errors.New("workspace change monitor truncated")
			}
			name, _, _ := strings.Cut(string(buf[off+syscall.SizeofInotifyEvent:end]), "\x00")
			if !excluded(name) || ev.Mask&syscall.IN_Q_OVERFLOW != 0 {
				return errors.New("workspace changed during the point-in-time copy")
			}
			off = end
		}
	}
}

func captureView(dir, workspace, slot string, scheduled, finalBoundary time.Time) (out stagedSnapshot) {
	start, clock := SampleClock()
	out.shot = Snapshot{Slot: slot, Scheduled: scheduled.UTC(), Observed: clock}
	defer func() {
		out.shot.CopyNS = time.Since(start).Nanoseconds()
		if out.shot.Miss != "" && out.path != "" {
			_ = os.Remove(out.path)
			out.path = ""
		}
	}()
	root, err := os.OpenRoot(workspace)
	if err != nil {
		out.shot.Miss = "workspace inaccessible"
		return out
	}
	defer root.Close()
	origin, err := root.Stat(".")
	if err != nil {
		out.shot.Miss = "workspace identity unavailable"
		return out
	}
	watch, err := watchCopy()
	if err != nil {
		out.shot.Miss = "workspace change monitor unavailable"
		return out
	}
	defer syscall.Close(watch.fd)
	addWatch := func(name string) error {
		_, err := syscall.InotifyAddWatch(watch.fd, filepath.Join(workspace, name), copyMask)
		return err
	}
	before, err := view(root, nil, addWatch)
	if err != nil || watch.check() != nil {
		out.shot.Miss = "workspace could not be checked before copying"
		return out
	}
	_, out.shot.Observed = SampleClock()
	stage, err := os.CreateTemp(filepath.Join(dir, Directory), ".shadow-*.tmp")
	if err != nil {
		out.shot.Miss = "snapshot staging unavailable"
		return out
	}
	out.path = stage.Name()
	tarWriter := tar.NewWriter(stage)
	copied, err := view(root, tarWriter, nil)
	if errors.Join(err, tarWriter.Close(), stage.Close()) != nil {
		out.shot.Miss = "workspace copy failed"
		return out
	}
	after, err := view(root, nil, nil)
	current, statErr := os.Lstat(workspace)
	if err != nil || statErr != nil || !os.SameFile(origin, current) || watch.check() != nil ||
		!reflect.DeepEqual(before, copied) || !reflect.DeepEqual(copied, after) {
		out.shot.Miss = "workspace changed or could not be checked during copying"
		return out
	}
	if err := verifyLinks(copied); err != nil {
		out.shot.Miss = err.Error()
		return out
	}
	if !finalBoundary.IsZero() {
		for _, e := range copied {
			if time.Unix(e.Ctime.Sec, e.Ctime.Nsec).After(finalBoundary) {
				out.shot.Miss = "workspace change time is later than t_end"
				return out
			}
		}
	}
	out.tree = copied
	return out
}

func (s *stagedSnapshot) release() {
	if s.path != "" {
		_ = os.Remove(s.path)
		s.path = ""
	}
}

func (s *stagedSnapshot) archive(dir string) {
	defer s.release()
	if s.shot.Miss != "" {
		return
	}
	start := time.Now()
	defer func() { s.shot.ArchiveNS = time.Since(start).Nanoseconds() }()
	f, err := os.CreateTemp(filepath.Join(dir, Directory), ".shadow-zstd-*.tmp")
	if err != nil {
		s.shot.Miss = "snapshot compression staging unavailable"
		return
	}
	defer os.Remove(f.Name())
	cmd := exec.Command("zstd", "-q", "-c", "--", s.path)
	cmd.Stdout = f
	if errors.Join(cmd.Run(), f.Sync(), f.Close()) != nil {
		s.shot.Miss = "snapshot compression failed"
		return
	}
	digest, n, err := hashFile(f.Name())
	if err == nil {
		s.shot.Archive, err = publishBlob(dir, f.Name(), "snapshots", ".tar.zst", digest, n)
	}
	if err != nil {
		s.shot.Miss = "snapshot blob could not be published"
	}
}

// Shadows stages snapshots during the run and compresses them after t_end.
type Shadows struct {
	dir, workspace, sessions string
	producer                 *Producer
	baseline                 stagedSnapshot
	periodic                 []stagedSnapshot
	stop, done               chan struct{}
	bounds                   Boundaries
}

func NewShadows(dir, workspace, sessions string) (*Shadows, error) {
	p, err := StartProducer(dir, "snapshot", time.Now())
	if err != nil {
		return nil, err
	}
	return &Shadows{dir: dir, workspace: workspace, sessions: sessions, producer: p}, nil
}

func (s *Shadows) Baseline(starter, expectedHash string) {
	start := time.Now()
	defer func() { s.baseline.shot.CopyNS = time.Since(start).Nanoseconds() }()
	s.baseline = captureView(s.dir, s.workspace, "baseline", time.Now(), time.Time{})
	if s.baseline.shot.Miss != "" {
		return
	}
	list, err := taskmanifest.Listing(starter)
	if err != nil || taskmanifest.TreeSHA256(list) != expectedHash || !matchesStarter(s.baseline.tree, starter, list) {
		s.baseline.shot.Miss = "delivery workspace differs from the verified starter"
		s.baseline.release()
	}
}

func matchesStarter(copied tree, starter string, list []taskmanifest.Entry) bool {
	trusted, err := os.OpenRoot(starter)
	if err != nil {
		return false
	}
	defer trusted.Close()
	if len(list) == 0 && len(copied) > 1 {
		return false
	}
	expect, err := view(trusted, nil, nil)
	if err != nil || len(expect) != len(copied) {
		return false
	}
	for name, e := range expect {
		got, ok := copied[name]
		if !ok || e.Mode.Type() != got.Mode.Type() || (!e.Mode.IsDir() && (e.Mode&0o111 != 0) != (got.Mode&0o111 != 0)) || e.Hash != got.Hash || e.Target != got.Target {
			return false
		}
	}
	return true
}

func (s *Shadows) Delivery(prepareEnd time.Time) time.Time {
	now, clock := SampleClock()
	s.bounds.PrepareEnd, s.bounds.Delivery = prepareEnd.UTC(), clock
	s.baseline.shot.Scheduled = clock.UTC
	zero := int64(0)
	s.baseline.shot.ElapsedNS = &zero
	return now
}

func (s *Shadows) Start(delivery, t0 time.Time) {
	s.bounds.T0 = t0.UTC()
	if t0.IsZero() {
		return
	}
	offset := t0.Sub(delivery).Nanoseconds()
	s.bounds.DeliveryToT0NS = &offset
	start := delivery.Add(time.Duration(offset))
	s.stop, s.done = make(chan struct{}), make(chan struct{})
	go func() {
		defer close(s.done)
		for i, at := 1, start.Add(Cadence); ; i, at = i+1, at.Add(Cadence) {
			timer := time.NewTimer(time.Until(at))
			select {
			case <-s.stop:
				timer.Stop()
				return
			case <-timer.C:
			}
			if time.Now().After(at.Add(Cadence)) {
				_, clock := SampleClock()
				s.periodic = append(s.periodic, stagedSnapshot{shot: Snapshot{Slot: strconv.Itoa(i), Scheduled: at.UTC(), Observed: clock, Miss: "snapshot cadence elapsed before capture"}})
				continue
			}
			s.periodic = append(s.periodic, captureView(s.dir, s.workspace, strconv.Itoa(i), at, time.Time{}))
		}
	}()
}

func (s *Shadows) stopPeriodic() {
	if s.stop != nil {
		close(s.stop)
		<-s.done
		s.stop = nil
	}
}

func (s *Shadows) Abort() {
	s.stopPeriodic()
	s.baseline.release()
	for i := range s.periodic {
		s.periodic[i].release()
	}
	_ = s.producer.Close(time.Now(), 1)
}

func (s *Shadows) Finish(end time.Time, endClock Clock, stoppedAtEnd bool) (Boundaries, error) {
	s.stopPeriodic()
	s.bounds.TEnd, s.bounds.End = end.UTC(), endClock
	n := slotCount(s.bounds.T0, end)
	for i := n; i < len(s.periodic); i++ {
		s.periodic[i].release()
	}
	s.periodic = s.periodic[:min(n, len(s.periodic))]
	if len(s.periodic) < n {
		for i := len(s.periodic) + 1; i <= n; i++ {
			s.periodic = append(s.periodic, stagedSnapshot{shot: Snapshot{Slot: strconv.Itoa(i), Scheduled: s.bounds.T0.Add(time.Duration(i) * Cadence), Observed: endClock, Miss: "scheduled observation unavailable at run end"}})
		}
	}
	final := captureView(s.dir, s.workspace, "final", end, end)
	if !stoppedAtEnd {
		final.shot.Miss = "executor exit at t_end could not be established"
	}
	_, aligned := clockDelta(s.bounds.Delivery, endClock)
	shots := append([]stagedSnapshot{s.baseline}, s.periodic...)
	shots = append(shots, final)
	var prior tree
	var priorObservation time.Time
	for i := range shots {
		shot := &shots[i]
		if shot.shot.Slot != "baseline" {
			d, ok := clockDelta(s.bounds.Delivery, shot.shot.Observed)
			if !ok || !aligned || s.bounds.DeliveryToT0NS == nil {
				shot.shot.Miss = "delivery and observation clocks could not be aligned"
			} else {
				elapsed := d.Nanoseconds() - *s.bounds.DeliveryToT0NS
				if shot.shot.Slot == "final" {
					elapsed = end.Sub(s.bounds.T0).Nanoseconds()
				}
				shot.shot.ElapsedNS = &elapsed
			}
		}
		shot.archive(s.dir)
		if prior != nil && shot.shot.Archive != nil {
			shot.shot.Changes = compareChanges(s.sessions, prior, shot.tree, priorObservation, shot.shot.Observed.UTC)
		}
		if shot.shot.Changes == "" {
			shot.shot.Changes = "no verified adjacent pair"
		}
		prior, priorObservation = nil, shot.shot.Observed.UTC
		if shot.shot.Archive != nil {
			prior = shot.tree
		}
		s.producer.Emit("snapshot", shot.shot.Observed.UTC, shot.shot)
	}
	return s.bounds, s.producer.Close(time.Now(), 0)
}

// changedPaths returns observed state differences in stable path order. A pair
// of snapshots alone cannot establish the order of edits inside the interval.
func changedPaths(before, after tree) []string {
	var changed []string
	for path, a := range after {
		b, ok := before[path]
		if !ok || a.Hash != b.Hash || a.Mode != b.Mode || a.Target != b.Target {
			changed = append(changed, path)
		}
	}
	for path := range before {
		if _, ok := after[path]; !ok {
			changed = append(changed, path)
		}
	}
	sort.Strings(changed)
	return changed
}

func snapshotComparison(observed, logged []string) string {
	var absent, extra, repeats int
	actual := make(map[string]bool)
	seen := make(map[string]bool)
	for _, p := range observed {
		actual[p] = true
	}
	for _, p := range logged {
		if seen[p] {
			repeats++
		}
		if !seen[p] && !actual[p] {
			extra++
		}
		seen[p] = true
	}
	for _, p := range observed {
		if !seen[p] {
			absent++
		}
	}
	return fmt.Sprintf("changed=%d logged=%d absent=%d extra=%d repeated=%d. Snapshot order within the interval is unobserved", len(observed), len(logged), absent, extra, repeats)
}
