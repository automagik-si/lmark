package telemetry

import (
	"encoding/binary"
	"errors"
	"os"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// Relay stats file: 128 bytes, 16 little-endian uint64 slots. The relay (cmd/lmark-relay) maps it shared and
// updates the slots with atomic adds; a reader preads the 128 bytes at any time. Slot 0 is the magic.
const (
	RelayStatsMagic = "LMRELAY1"
	RelayStatsSize  = 128
)

// Slot indexes in the relay stats file.
const (
	StatMagic = iota
	StatPID
	StatStartMS
	StatConnsTotal
	StatConnsActive
	StatReqsTotal
	StatDropsTotal
	StatAbortsTotal
	StatBytesUp
	StatBytesDown
	StatLastUpMS
	StatLastDownMS
	StatUpdatedMS
	statReserved13
	statReserved14
	statReserved15
)

// RelayStats is one read of the relay stats file.
type RelayStats struct {
	PID, StartMS, ConnsTotal, ConnsActive, ReqsTotal, DropsTotal, AbortsTotal uint64
	BytesUp, BytesDown, LastUpMS, LastDownMS, UpdatedMS                       uint64
}

// ReadRelayStats reads the stats file. It returns an error when the file is missing, short or has another magic.
func ReadRelayStats(path string) (RelayStats, error) {
	var s RelayStats
	f, err := os.Open(path)
	if err != nil {
		return s, err
	}
	defer f.Close()
	var b [RelayStatsSize]byte
	if _, err := f.ReadAt(b[:], 0); err != nil {
		return s, err
	}
	return DecodeRelayStats(b[:])
}

// DecodeRelayStats decodes a 128-byte stats block.
func DecodeRelayStats(b []byte) (RelayStats, error) {
	var s RelayStats
	if len(b) < RelayStatsSize || string(b[:8]) != RelayStatsMagic {
		return s, errors.New("not a relay stats file")
	}
	u := func(i int) uint64 { return binary.LittleEndian.Uint64(b[i*8:]) }
	s = RelayStats{PID: u(StatPID), StartMS: u(StatStartMS), ConnsTotal: u(StatConnsTotal),
		ConnsActive: u(StatConnsActive), ReqsTotal: u(StatReqsTotal), DropsTotal: u(StatDropsTotal),
		AbortsTotal: u(StatAbortsTotal), BytesUp: u(StatBytesUp), BytesDown: u(StatBytesDown),
		LastUpMS: u(StatLastUpMS), LastDownMS: u(StatLastDownMS), UpdatedMS: u(StatUpdatedMS)}
	return s, nil
}

// RelayStatsWriter owns a shared mapping of the stats file. All methods are safe for concurrent use and are
// no-ops on a nil writer, so the relay runs the same with stats disabled.
type RelayStatsWriter struct {
	mem  []byte
	prev *RelayStats // what the file held before this writer reset it (a previous relay instance)
}

// OpenRelayStats creates or reuses the file at path, remembers its previous content, and resets it with this
// process's pid and start time.
func OpenRelayStats(path string, pid int, startMS uint64) (*RelayStatsWriter, error) {
	w := &RelayStatsWriter{}
	if old, err := ReadRelayStats(path); err == nil {
		w.prev = &old
	}
	f, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if err := f.Truncate(RelayStatsSize); err != nil {
		return nil, err
	}
	mem, err := syscall.Mmap(int(f.Fd()), 0, RelayStatsSize, syscall.PROT_READ|syscall.PROT_WRITE, syscall.MAP_SHARED)
	if err != nil {
		return nil, err
	}
	w.mem = mem
	for i := 1; i < RelayStatsSize/8; i++ {
		w.Set(i, 0)
	}
	w.Set(StatPID, uint64(pid))
	w.Set(StatStartMS, startMS)
	copy(w.mem[0:8], RelayStatsMagic)
	return w, nil
}

// Previous is the content the file held before OpenRelayStats reset it, or nil.
func (w *RelayStatsWriter) Previous() *RelayStats {
	if w == nil {
		return nil
	}
	return w.prev
}

func (w *RelayStatsWriter) slot(i int) *uint64 {
	return (*uint64)(unsafe.Pointer(&w.mem[i*8]))
}

// Add adds d to slot i.
func (w *RelayStatsWriter) Add(i int, d uint64) {
	if w == nil || w.mem == nil {
		return
	}
	atomic.AddUint64(w.slot(i), d)
}

// Set stores v in slot i.
func (w *RelayStatsWriter) Set(i int, v uint64) {
	if w == nil || w.mem == nil {
		return
	}
	atomic.StoreUint64(w.slot(i), v)
}

// Get loads slot i.
func (w *RelayStatsWriter) Get(i int) uint64 {
	if w == nil || w.mem == nil {
		return 0
	}
	return atomic.LoadUint64(w.slot(i))
}

// Close unmaps the file. The counters stay in the file for readers.
func (w *RelayStatsWriter) Close() error {
	if w == nil || w.mem == nil {
		return nil
	}
	err := syscall.Munmap(w.mem)
	w.mem = nil
	return err
}
