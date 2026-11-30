package deploy

import (
	"sync"
)

// LogEvent represents a single streamed deployment line or terminal status event.
type LogEvent struct {
	DeployID int64  `json:"deploy_id"`
	Line     string `json:"line,omitempty"`
	Done     bool   `json:"done,omitempty"`
	Status   string `json:"status,omitempty"`
}

type streamState struct {
	lines  []string
	done   bool
	status string
	subs   map[chan LogEvent]struct{}
}

// LogHub fans out live deployment output to WebSocket subscribers with replay history.
type LogHub struct {
	mu      sync.Mutex
	streams map[int64]*streamState
}

// NewLogHub constructs a LogHub.
func NewLogHub() *LogHub {
	return &LogHub{
		streams: make(map[int64]*streamState),
	}
}

// Publish appends a line to the deployment buffer and broadcasts it to all subscribers.
func (h *LogHub) Publish(deployID int64, line string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.ensure(deployID)
	st.lines = append(st.lines, line)
	ev := LogEvent{DeployID: deployID, Line: line}
	for ch := range st.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Finish marks a deployment stream complete and notifies subscribers.
func (h *LogHub) Finish(deployID int64, status string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.ensure(deployID)
	st.done = true
	st.status = status
	ev := LogEvent{DeployID: deployID, Done: true, Status: status}
	for ch := range st.subs {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Subscribe returns buffered lines, current completion state, a live channel, and an unsubscribe func.
func (h *LogHub) Subscribe(deployID int64) (history []string, done bool, status string, ch <-chan LogEvent, cancel func()) {
	h.mu.Lock()
	defer h.mu.Unlock()
	st := h.ensure(deployID)
	history = append([]string(nil), st.lines...)
	done = st.done
	status = st.status

	subCh := make(chan LogEvent, 128)
	st.subs[subCh] = struct{}{}

	cancel = func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		if cur, ok := h.streams[deployID]; ok {
			delete(cur.subs, subCh)
			close(subCh)
		}
	}
	return history, done, status, subCh, cancel
}

func (h *LogHub) ensure(deployID int64) *streamState {
	st, ok := h.streams[deployID]
	if !ok {
		st = &streamState{
			subs: make(map[chan LogEvent]struct{}),
		}
		h.streams[deployID] = st
	}
	return st
}
