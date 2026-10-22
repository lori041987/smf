package context

import (
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/free5gc/openapi/models"
)

// #WNC PDU-DROP/REGISTRY
// DropMode names how a drop entry takes a PDU session down.
type DropMode string

const (
	DropModeGraceful  DropMode = "graceful"
	DropModeBlackhole DropMode = "blackhole"
	DropModeSilent    DropMode = "silent"
)

// #WNC PDU-DROP/REGISTRY
// DropSelector picks the PDU sessions that a drop entry applies to.
// An empty Supi matches every UE. An empty Snssai.Sd matches only sessions that have no SD.
type DropSelector struct {
	Dnn    string        `json:"dnn"`
	Snssai models.Snssai `json:"snssai"`
	Supi   string        `json:"supi,omitempty"`
}

// #WNC PDU-DROP/REGISTRY
// Matches reports whether a PDU session with this SUPI, DNN and S-NSSAI falls under the selector.
func (s DropSelector) Matches(supi, dnn string, snssai *models.Snssai) bool {
	if snssai == nil || s.Dnn != dnn || s.Snssai.Sst != snssai.Sst {
		return false
	}
	if !strings.EqualFold(s.Snssai.Sd, snssai.Sd) {
		return false
	}
	return s.Supi == "" || s.Supi == supi
}

// #WNC PDU-DROP/REGISTRY
// sameSelector reports whether two selectors pick exactly the same sessions.
func sameSelector(a, b DropSelector) bool {
	return a.Dnn == b.Dnn && a.Supi == b.Supi && a.Snssai.Sst == b.Snssai.Sst &&
		strings.EqualFold(a.Snssai.Sd, b.Snssai.Sd)
}

// #WNC PDU-DROP/REGISTRY
// DropEntry is one record in the drop list, created by one POST /pdu-drop call.
// The fields do not change after Add stores the entry.
type DropEntry struct {
	DropId                string       `json:"dropId"`
	Mode                  DropMode     `json:"mode"`
	Selector              DropSelector `json:"selector"`
	ReleaseCause          uint8        `json:"releaseCause"`
	RejectCause           uint8        `json:"rejectCause"`
	Backoff               *GPRSTimer3  `json:"-"`
	EncodedBackoffSeconds uint32       `json:"encodedBackoffSeconds"`
	CreatedAt             time.Time    `json:"createdAt"`
}

// #WNC PDU-DROP/REGISTRY
// DropRegistry holds the drop entries in creation order, so the oldest matching entry is found first.
type DropRegistry struct {
	mu      sync.Mutex
	lastId  uint64
	entries []*DropEntry
}

var dropRegistry = NewDropRegistry()

func NewDropRegistry() *DropRegistry {
	return &DropRegistry{}
}

// #WNC PDU-DROP/REGISTRY
// GetDropRegistry returns the drop list shared by the whole SMF.
func GetDropRegistry() *DropRegistry {
	return dropRegistry
}

// #WNC PDU-DROP/REGISTRY
// Add stores the entry and fills in DropId and CreatedAt.
// When an entry with the same mode and selector already exists, Add stores nothing and returns that DropId.
func (r *DropRegistry) Add(entry *DropEntry) (conflictId string, added bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.entries {
		if e.Mode == entry.Mode && sameSelector(e.Selector, entry.Selector) {
			return e.DropId, false
		}
	}
	r.lastId++
	entry.DropId = strconv.FormatUint(r.lastId, 10)
	entry.CreatedAt = time.Now()
	r.entries = append(r.entries, entry)
	return "", true
}

// #WNC PDU-DROP/REGISTRY
// Match returns the oldest entry that matches the session and passes the filter, or nil.
// A nil filter accepts every entry.
func (r *DropRegistry) Match(
	supi, dnn string, snssai *models.Snssai, filter func(*DropEntry) bool,
) *DropEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.entries {
		if e.Selector.Matches(supi, dnn, snssai) && (filter == nil || filter(e)) {
			return e
		}
	}
	return nil
}

// #WNC PDU-DROP/REGISTRY
// Get returns the entry with this DropId, or nil.
func (r *DropRegistry) Get(dropId string) *DropEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, e := range r.entries {
		if e.DropId == dropId {
			return e
		}
	}
	return nil
}

// #WNC PDU-DROP/REGISTRY
// Remove deletes the entry with this DropId and reports whether one was found.
func (r *DropRegistry) Remove(dropId string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for i, e := range r.entries {
		if e.DropId == dropId {
			r.entries = append(r.entries[:i], r.entries[i+1:]...)
			return true
		}
	}
	return false
}

// #WNC PDU-DROP/REGISTRY
// List returns a copy of the entry list, oldest first. An empty list is a non-nil empty slice,
// so the HTTP answer is [] and not null.
func (r *DropRegistry) List() []*DropEntry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]*DropEntry, 0, len(r.entries))
	return append(out, r.entries...)
}

// #WNC PDU-DROP/REGISTRY
// SMContextsMatching returns the SM contexts whose SUPI, DNN and S-NSSAI fall under the selector.
// The caller locks each SM context before changing it.
func SMContextsMatching(sel DropSelector) []*SMContext {
	var out []*SMContext
	smContextPool.Range(func(_, value interface{}) bool {
		sc := value.(*SMContext)
		if sc.SmfPduSessionSmContextCreateData != nil && sel.Matches(sc.Supi, sc.Dnn, sc.SNssai) {
			out = append(out, sc)
		}
		return true
	})
	return out
}
