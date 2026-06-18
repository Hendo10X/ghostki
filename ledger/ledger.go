// Package ledger persists the lifecycle state of every burner Ghostki spawns.
//
// This is the part competitors don't bundle: knowing what was created, what it
// holds, and whether its funds have been reclaimed. The ledger is the source of
// truth for fund/sweep/burn.
package ledger

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"
)

// Status tracks where a burner is in its lifecycle.
type Status string

const (
	StatusActive Status = "active" // spawned, possibly funded, key live
	StatusSwept  Status = "swept"  // funds returned home, key still present
	StatusBurned Status = "burned" // key destroyed and scrubbed from .env
)

// Entry is one burner wallet's full record.
type Entry struct {
	Label      string    `json:"label"`
	Address    string    `json:"address"`
	Path       string    `json:"path,omitempty"`
	Index      uint32    `json:"index"`
	PrivateKey string    `json:"privateKey,omitempty"` // cleared on burn
	Mnemonic   string    `json:"mnemonic,omitempty"`   // cleared on burn
	Status     Status    `json:"status"`
	CreatedAt  time.Time `json:"createdAt"`
	FundedWei  string    `json:"fundedWei,omitempty"`
	SweptWei   string    `json:"sweptWei,omitempty"`
	TxHistory  []string  `json:"txHistory,omitempty"`
	Injected   bool      `json:"injected"` // present in .env
}

// Ledger is the on-disk collection of entries.
type Ledger struct {
	path    string
	Entries []*Entry `json:"entries"`
}

// DefaultPath is where the ledger lives, relative to the working directory.
func DefaultPath() string { return filepath.Join(".ghostki", "ledger.json") }

// Load reads the ledger, returning an empty one if the file doesn't exist yet.
func Load(path string) (*Ledger, error) {
	l := &Ledger{path: path}
	data, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return l, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, l); err != nil {
		return nil, fmt.Errorf("corrupt ledger %s: %w", path, err)
	}
	return l, nil
}

// Save atomically writes the ledger to disk.
func (l *Ledger) Save() error {
	if err := os.MkdirAll(filepath.Dir(l.path), 0o700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	tmp := l.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, l.path)
}

// Add appends an entry and persists.
func (l *Ledger) Add(e *Entry) error {
	l.Entries = append(l.Entries, e)
	return l.Save()
}

// Get returns the entry matching an address or label (case-sensitive address,
// exact label), or nil.
func (l *Ledger) Get(ref string) *Entry {
	for _, e := range l.Entries {
		if e.Address == ref || e.Label == ref {
			return e
		}
	}
	return nil
}

// Active returns entries whose key is still live (not burned).
func (l *Ledger) Active() []*Entry {
	var out []*Entry
	for _, e := range l.Entries {
		if e.Status != StatusBurned {
			out = append(out, e)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].CreatedAt.After(out[j].CreatedAt) })
	return out
}

// NextIndex returns the next unused derivation index.
func (l *Ledger) NextIndex() uint32 {
	var max int = -1
	for _, e := range l.Entries {
		if int(e.Index) > max {
			max = int(e.Index)
		}
	}
	return uint32(max + 1)
}
