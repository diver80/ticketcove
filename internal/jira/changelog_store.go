package jira

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"time"
)

const (
	changeRetention     = 30 * 24 * time.Hour
	maxEntriesPerSource = 500
	ownMembershipWindow = 10 * time.Minute
)

// ChangeLog keeps the changelog entries of all sources on disk next to the
// configuration (changelog.json). It is safe for concurrent use.
type ChangeLog struct {
	mu      sync.Mutex
	saveMu  sync.Mutex
	path    string
	data    changeLogFile
	version uint64
}

type changeLogFile struct {
	Version int                         `json:"version"`
	Sources map[string]*sourceChangeLog `json:"sources"`
}

type sourceChangeLog struct {
	Watermark   time.Time     `json:"watermark"`
	Backfilling bool          `json:"backfilling,omitempty"`
	ReadAt      time.Time     `json:"read_at"`
	Entries     []ChangeEntry `json:"entries"`
}

// OpenChangeLog opens the changelog at path; a missing or corrupt file starts empty.
func OpenChangeLog(path string) *ChangeLog {
	l := &ChangeLog{path: path}
	if path != "" {
		if data, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(data, &l.data)
		}
	}
	if l.data.Sources == nil {
		l.data.Sources = map[string]*sourceChangeLog{}
	}
	return l
}

func (l *ChangeLog) sourceLocked(id string) *sourceChangeLog {
	sl := l.data.Sources[id]
	if sl == nil {
		sl = &sourceChangeLog{}
		l.data.Sources[id] = sl
	}
	return sl
}

// Version changes whenever entries or read marks change.
func (l *ChangeLog) Version() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.version
}

// Watermark returns the "since" timestamp for a source's next changes check.
func (l *ChangeLog) Watermark(srcID string) time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	if sl := l.data.Sources[srcID]; sl != nil {
		return sl.Watermark
	}
	return time.Time{}
}

// Merge stores the result of a changes check and returns newly added entries.
// history is true for the initial look-back (marked read and not announced).
func (l *ChangeLog) Merge(srcID string, ch SourceChanges, now time.Time) (added []ChangeEntry, history bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	sl := l.sourceLocked(srcID)
	history = ch.Backfill || sl.Backfilling
	added = l.addLocked(sl, srcID, ch.Entries, now)
	if !ch.Watermark.IsZero() {
		sl.Watermark = ch.Watermark
	}
	if history {
		sl.Backfilling = !ch.Complete
		sl.ReadAt = now
	}
	return added, history
}

// Add stores entries without touching the watermark (e.g. filter membership changes).
func (l *ChangeLog) Add(srcID string, entries []ChangeEntry, now time.Time) []ChangeEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.addLocked(l.sourceLocked(srcID), srcID, entries, now)
}

func (l *ChangeLog) addLocked(sl *sourceChangeLog, srcID string, entries []ChangeEntry, now time.Time) []ChangeEntry {
	known := make(map[string]bool, len(sl.Entries))
	for _, e := range sl.Entries {
		known[e.ID] = true
	}
	var added []ChangeEntry
	for _, e := range entries {
		if e.ID == "" || known[e.ID] || now.Sub(e.At) > changeRetention {
			continue
		}
		known[e.ID] = true
		e.SourceID = srcID
		e.Arrived = now
		added = append(added, e)
	}
	sl.Entries = append(sl.Entries, added...)
	attributeMembership(sl.Entries)
	sortNewestFirst(sl.Entries)
	sl.Entries = pruneEntries(sl.Entries, now)
	sortNewestFirst(added)
	if len(added) > 0 {
		l.version++
	}
	return added
}

func attributeMembership(entries []ChangeEntry) {
	own := map[string][]time.Time{}
	for _, e := range entries {
		if e.Own && e.Kind != ChangeAdded && e.Kind != ChangeRemoved {
			own[e.IssueKey] = append(own[e.IssueKey], e.At)
		}
	}
	for i, e := range entries {
		if e.Own || (e.Kind != ChangeAdded && e.Kind != ChangeRemoved) {
			continue
		}
		for _, at := range own[e.IssueKey] {
			if d := e.At.Sub(at); d <= ownMembershipWindow && d >= -ownMembershipWindow {
				entries[i].Own = true
				break
			}
		}
	}
}

func sortNewestFirst(entries []ChangeEntry) {
	slices.SortStableFunc(entries, func(a, b ChangeEntry) int { return b.At.Compare(a.At) })
}

func pruneEntries(entries []ChangeEntry, now time.Time) []ChangeEntry {
	if len(entries) > maxEntriesPerSource {
		entries = entries[:maxEntriesPerSource]
	}
	for len(entries) > 0 && now.Sub(entries[len(entries)-1].At) > changeRetention {
		entries = entries[:len(entries)-1]
	}
	return entries
}

// Entries returns entries of the given sources (all when ids is empty), newest first.
func (l *ChangeLog) Entries(ids ...string) []ChangeEntry {
	l.mu.Lock()
	defer l.mu.Unlock()
	var out []ChangeEntry
	for id, sl := range l.data.Sources {
		if len(ids) == 0 || slices.Contains(ids, id) {
			out = append(out, sl.Entries...)
		}
	}
	sortNewestFirst(out)
	return out
}

// ReadAt returns per source up to when arrived entries count as read.
func (l *ChangeLog) ReadAt() map[string]time.Time {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := make(map[string]time.Time, len(l.data.Sources))
	for id, sl := range l.data.Sources {
		out[id] = sl.ReadAt
	}
	return out
}

// IsUnread reports whether an entry arrived after readAt. Own changes are never unread.
func IsUnread(e ChangeEntry, readAt time.Time) bool {
	return !e.Own && e.Arrived.After(readAt)
}

// Unread counts unread entries for the given sources (all when ids is empty).
func (l *ChangeLog) Unread(ids ...string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for id, sl := range l.data.Sources {
		if len(ids) > 0 && !slices.Contains(ids, id) {
			continue
		}
		for _, e := range sl.Entries {
			if IsUnread(e, sl.ReadAt) {
				n++
			}
		}
	}
	return n
}

// MarkRead marks all entries of the given sources (all when ids is empty) arrived up to t as read.
func (l *ChangeLog) MarkRead(t time.Time, ids ...string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for id, sl := range l.data.Sources {
		if (len(ids) == 0 || slices.Contains(ids, id)) && t.After(sl.ReadAt) {
			sl.ReadAt = t
			l.version++
		}
	}
}

// Retain drops sources that are no longer configured.
func (l *ChangeLog) Retain(ids []string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for id := range l.data.Sources {
		if !slices.Contains(ids, id) {
			delete(l.data.Sources, id)
			l.version++
		}
	}
}

// Save writes the changelog atomically with owner-only permissions.
func (l *ChangeLog) Save() error {
	if l.path == "" {
		return nil
	}
	l.saveMu.Lock()
	defer l.saveMu.Unlock()
	l.mu.Lock()
	l.data.Version = 1
	data, err := json.Marshal(l.data)
	l.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return err
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.path)
}
