package runner

import (
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

// Watcher reports file changes under a set of directory trees with inotify (new directories are watched as they
// appear), so the runner learns of session events and workspace changes when they happen instead of polling.
type Watcher struct {
	fd    int
	f     *os.File
	mu    sync.Mutex
	dirs  map[int]string
	roots map[string]string // root -> label
	last  map[string]time.Time
	count map[string]int64
	ch    chan string
}

const watchMask = syscall.IN_CREATE | syscall.IN_MODIFY | syscall.IN_CLOSE_WRITE | syscall.IN_MOVED_TO |
	syscall.IN_MOVED_FROM | syscall.IN_DELETE | syscall.IN_ATTRIB

// NewWatcher starts watching. Each root carries a label (for example "session" or "workspace"); a root that does
// not exist yet is watched once its parent shows it.
func NewWatcher(roots map[string]string) (*Watcher, error) {
	fd, err := syscall.InotifyInit1(syscall.IN_NONBLOCK | syscall.IN_CLOEXEC)
	if err != nil {
		return nil, err
	}
	w := &Watcher{fd: fd, f: os.NewFile(uintptr(fd), "inotify"), dirs: map[int]string{}, roots: roots,
		last: map[string]time.Time{}, count: map[string]int64{}, ch: make(chan string, 1024)}
	for root := range roots {
		if _, err := os.Stat(root); err == nil {
			w.addTree(root)
		} else {
			w.add(filepath.Dir(root))
		}
	}
	go w.loop()
	return w, nil
}

func (w *Watcher) add(dir string) {
	wd, err := syscall.InotifyAddWatch(w.fd, dir, watchMask)
	if err == nil {
		w.mu.Lock()
		w.dirs[wd] = dir
		w.mu.Unlock()
	}
}

func (w *Watcher) addTree(root string) {
	_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.IsDir() {
			w.add(p)
		}
		return nil
	})
}

func (w *Watcher) label(path string) string {
	for root, l := range w.roots {
		if path == root || len(path) > len(root) && path[:len(root)] == root && path[len(root)] == '/' {
			return l
		}
	}
	return ""
}

func (w *Watcher) loop() {
	buf := make([]byte, 64<<10)
	for {
		n, err := w.f.Read(buf)
		if err != nil {
			close(w.ch)
			return
		}
		now := time.Now()
		for off := 0; off+syscall.SizeofInotifyEvent <= n; {
			ev := (*syscall.InotifyEvent)(unsafe.Pointer(&buf[off]))
			nameBytes := buf[off+syscall.SizeofInotifyEvent : off+syscall.SizeofInotifyEvent+int(ev.Len)]
			off += syscall.SizeofInotifyEvent + int(ev.Len)
			name := string(nameBytes)
			for i := 0; i < len(name); i++ {
				if name[i] == 0 {
					name = name[:i]
					break
				}
			}
			w.mu.Lock()
			dir := w.dirs[int(ev.Wd)]
			w.mu.Unlock()
			p := filepath.Join(dir, name)
			if ev.Mask&syscall.IN_ISDIR != 0 && ev.Mask&(syscall.IN_CREATE|syscall.IN_MOVED_TO) != 0 {
				if _, isRoot := w.roots[p]; isRoot || w.label(p) != "" {
					w.addTree(p)
				}
			}
			l := w.label(p)
			if l == "" {
				continue
			}
			w.mu.Lock()
			w.last[l] = now
			w.count[l]++
			w.mu.Unlock()
			select {
			case w.ch <- l:
			default:
			}
		}
	}
}

// Last returns the time of the newest change per label.
func (w *Watcher) Last() map[string]time.Time {
	w.mu.Lock()
	defer w.mu.Unlock()
	out := map[string]time.Time{}
	for k, v := range w.last {
		out[k] = v
	}
	return out
}

// Events is a channel that receives a label after changes (coalesced when the reader is slow).
func (w *Watcher) Events() <-chan string { return w.ch }

// Close stops the watcher.
func (w *Watcher) Close() { _ = w.f.Close() }

// WaitFor waits until cond holds, re-checking after every change, or until the timeout.
func (w *Watcher) WaitFor(cond func() bool, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if cond() {
			return true
		}
		left := time.Until(deadline)
		if left <= 0 {
			return false
		}
		select {
		case _, ok := <-w.ch:
			if !ok {
				return cond()
			}
		case <-time.After(left):
			return cond()
		}
	}
}
