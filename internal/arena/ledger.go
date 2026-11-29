package arena

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"automagik.si/lmark/internal/probe"
	"automagik.si/lmark/internal/rating"
)

type identity struct {
	Label, Person string
	Tier          Tier
	Codes         map[string]string // hash of a single-use local code -> opaque credential key
	Erasing       bool
}

type session struct {
	ID, CSRF, Person, Credential, Device string
	Tier                                 Tier
	Consent                              string
	Last                                 time.Time
	Status                               string
	Receipt                              string
}

type assignment struct {
	Handle, Session, Person string
	Runs, Sides             [2]string
	Expires                 time.Time
	Credit                  [2]time.Duration
	Check                   rating.Outcome
	Position, CheckSlot     int
	Ended                   string
	Vote                    *ballot
}

type ballot struct {
	Outcome rating.Outcome
	Receipt string
}

type event struct {
	Seq        uint64
	At         time.Time
	Kind       string
	Person     string
	Session    *session
	Draw       *assignment
	ID, Status string
	Vote       *ballot
	Credit     [2]time.Duration `json:",omitzero"`
}

type debit struct {
	At     time.Time
	Limits [3]string
}

type ledger struct {
	root *os.Root
	lock *os.File
	seq  uint64
	dead error
}

func openLedger(dir string) (*ledger, error) {
	store, err := probe.OpenStore(dir, "", "", "")
	if err != nil {
		return nil, err
	}
	lock, err := store.OpenFile("lock", os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		store.Close()
		return nil, err
	}
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		lock.Close()
		store.Close()
		return nil, errors.New("this arena directory already has a writer")
	}
	l := &ledger{root: store.Root, lock: lock}
	for _, group := range []string{".", "events", "cuts"} {
		if err := l.clearStaging(group); err != nil {
			l.close()
			return nil, err
		}
	}
	return l, nil
}

func (l *ledger) close() error { return errors.Join(l.lock.Close(), l.root.Close()) }

func eventPath(seq uint64) string { return fmt.Sprintf("events/%020d.json", seq) }

func (l *ledger) read(name string, dst any) error {
	data, err := l.root.ReadFile(name)
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(data))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if d.Decode(new(any)) != io.EOF {
		return errors.New("unexpected data after arena record")
	}
	return nil
}

func (l *ledger) write(name string, value any, immutable bool) error {
	if l.dead != nil {
		return errUnavailable
	}
	b, err := json.Marshal(value)
	if err == nil {
		err = probe.Write(l.root, name, b, immutable)
	}
	if err == nil {
		group, _, nested := strings.Cut(name, "/")
		if nested {
			err = l.sync(group)
		}
	}
	if err == nil {
		err = l.sync(".")
	}
	if err != nil {
		l.dead = err
		return errUnavailable
	}
	return nil
}

func (l *ledger) sync(name string) error {
	dir, err := l.root.Open(name)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

func (l *ledger) contents(group string) ([]string, error) {
	dir, err := l.root.Open(group)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	names, err := dir.Readdirnames(-1)
	if err = errors.Join(err, dir.Close()); err != nil {
		return nil, err
	}
	slices.Sort(names)
	return names, nil
}

// A process interrupted inside the atomic writer can leave a staging file.
// Remove such files before any consent or retention decisions are replayed.
func (l *ledger) clearStaging(group string) error {
	names, err := l.contents(group)
	if err != nil {
		return err
	}
	removed := false
	for _, name := range names {
		suffix, staged := strings.CutPrefix(name, ".write-")
		_, validHex := hex.DecodeString(suffix)
		if staged && len(suffix) == 32 && validHex == nil {
			if err := l.root.Remove(group + "/" + name); err != nil {
				return err
			}
			removed = true
		}
	}
	if removed {
		return l.sync(group)
	}
	return nil
}

func (l *ledger) replay() ([]event, error) {
	names, err := l.contents("events")
	if err != nil {
		return nil, err
	}
	out := make([]event, 0, len(names))
	for _, name := range names {
		seq, err := strconv.ParseUint(strings.TrimSuffix(name, ".json"), 10, 64)
		if err != nil || seq <= l.seq || "events/"+name != eventPath(seq) {
			return nil, errors.New("invalid arena ledger sequence")
		}
		var entry event
		if err := l.read(eventPath(seq), &entry); err != nil {
			return nil, err
		}
		if entry.Seq != seq {
			return nil, errors.New("arena ledger record does not match its position")
		}
		l.seq = seq
		out = append(out, entry)
	}
	return out, nil
}

func (l *ledger) commit(entry event) (event, error) {
	entry.Seq = l.seq + 1
	if err := l.write(eventPath(entry.Seq), entry, true); err != nil {
		return event{}, err
	}
	l.seq = entry.Seq
	return entry, nil
}

func (l *ledger) erase(entries []event, people map[string]bool) error {
	for _, entry := range entries {
		if !people[entry.Person] {
			continue
		}
		if err := l.root.Remove(eventPath(entry.Seq)); err != nil && !errors.Is(err, os.ErrNotExist) {
			l.dead = err
			return errUnavailable
		}
	}
	if err := l.sync("events"); err != nil {
		l.dead = err
		return errUnavailable
	}
	return nil
}
