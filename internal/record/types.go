package record

import "time"

type HTTPMeta struct {
	ContentType     string `json:"content_type,omitempty"`
	ContentEncoding string `json:"content_encoding,omitempty"`
}

type RequestOpen struct {
	ID         string `json:"id"`
	Connection int    `json:"connection"`
	Ordinal    int    `json:"request_ordinal"`
}

type Terminal struct {
	ID              string           `json:"id"`
	Method          string           `json:"method,omitempty"`
	Path            string           `json:"path,omitempty"`
	Status          int              `json:"status,omitempty"`
	RequestHeaders  HTTPMeta         `json:"request_headers"`
	ResponseHeaders HTTPMeta         `json:"response_headers"`
	Request         *Ref             `json:"request"`
	Response        *Ref             `json:"response"`
	Start           time.Time        `json:"start"`
	FirstResponse   *time.Time       `json:"first_response,omitempty"`
	FirstBody       *time.Time       `json:"first_body,omitempty"`
	End             time.Time        `json:"end"`
	Completion      string           `json:"completion"`
	ModelAnswer     bool             `json:"model_answer,omitempty"`
	Model           string           `json:"model,omitempty"`
	Usage           map[string]int64 `json:"usage,omitempty"`
	Source          string           `json:"answer_source,omitempty"`
	Missing         string           `json:"attribution_missing,omitempty"`
	Phase           string           `json:"phase"`
}

type Clock struct {
	UTC    time.Time `json:"utc"`
	MonoNS string    `json:"monotonic_ns"`
}

type Boundaries struct {
	RelayRestarted bool      `json:"relay_restarted,omitempty"`
	PrepareEnd     time.Time `json:"prepare_end"`
	Delivery       Clock     `json:"delivery"`
	T0             time.Time `json:"t0"`
	DeliveryToT0NS *int64    `json:"delivery_to_t0_ns"`
	TEnd           time.Time `json:"t_end"`
	End            Clock     `json:"end"`
}

type Snapshot struct {
	Slot      string    `json:"slot"`
	Scheduled time.Time `json:"scheduled"`
	Observed  Clock     `json:"observed"`
	ElapsedNS *int64    `json:"elapsed_ns"`
	Archive   *Ref      `json:"archive"`
	Miss      string    `json:"miss,omitempty"`
	CopyNS    int64     `json:"copy_ns"`
	ArchiveNS int64     `json:"archive_ns"`
	Changes   string    `json:"changes,omitempty"`
}

type SourceCount struct {
	Events int `json:"events"`
	Starts int `json:"starts"`
	Stops  int `json:"stops"`
	Losses int `json:"losses"`
}

type Coverage struct {
	Traffic     bool     `json:"traffic_complete"`
	Attribution bool     `json:"attribution_complete"`
	Snapshots   bool     `json:"snapshots_complete"`
	Reasons     []string `json:"reasons"`
}

type Summary struct {
	Producers        map[string]SourceCount `json:"producers"`
	ClosedRequests   int                    `json:"closed_requests"`
	SnapshotAttempts int                    `json:"snapshot_attempts"`
	SnapshotMisses   int                    `json:"snapshot_misses"`
	Coverage         Coverage               `json:"coverage"`
}

type Served struct {
	Model    string `json:"model"`
	Requests int    `json:"requests"`
	Source   string `json:"source"`
}
