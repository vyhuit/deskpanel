// Package feed reads the status document that tells the panel what to show: a small JSON file with a
// list of items (label, state, value). Anything that can write or serve that JSON can feed the panel.
//
// Schema (version 1):
//
//	{
//	  "v": 1,                       optional; only 1 is accepted
//	  "generated_at": 1767225600,   optional; unix seconds when the producer wrote the document
//	  "now": 1767225630,            optional; the producer's clock when it answered (see Age)
//	  "since": 1767139200,          optional; unix seconds since when the overall state has held
//	  "note": "alert sent 12:03",   optional; one line shown under the list during an incident
//	  "items": [                    required; may be empty
//	    {"label": "web", "state": "ok", "value": "200 · 41 ms"}
//	  ]
//	}
//
// state is "ok", "warn" or "down". Any item that is down makes the whole panel show an incident.
package feed

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// Limits of one document.
const (
	MaxBytes = 1 << 20
	MaxItems = 64
)

var (
	ErrBadJSON = errors.New("feed: bad document")
	ErrVersion = errors.New("feed: unsupported schema version")
)

// State is the health of one item.
type State string

const (
	OK   State = "ok"
	Warn State = "warn"
	Down State = "down"
)

// Item is one line of status.
type Item struct {
	Label string
	State State
	Value string
}

// Doc is a decoded status document.
type Doc struct {
	GeneratedAt int64 // 0 = not given
	Now         int64 // 0 = not given
	Since       int64 // 0 = not given
	Note        string
	Items       []Item
}

// Count returns how many items are in state s.
func (d *Doc) Count(s State) int {
	n := 0
	for _, it := range d.Items {
		if it.State == s {
			n++
		}
	}
	return n
}

// Incident reports whether any item is down.
func (d *Doc) Incident() bool { return d.Count(Down) > 0 }

// Find returns the first item with that label (case-insensitive).
func (d *Doc) Find(label string) (Item, bool) {
	for _, it := range d.Items {
		if strings.EqualFold(it.Label, label) {
			return it, true
		}
	}
	return Item{}, false
}

type wire struct {
	V           *int   `json:"v"`
	GeneratedAt int64  `json:"generated_at"`
	Now         int64  `json:"now"`
	Since       int64  `json:"since"`
	Note        string `json:"note"`
	Items       *[]struct {
		Label string `json:"label"`
		State string `json:"state"`
		Value string `json:"value"`
	} `json:"items"`
}

// Parse decodes and validates a document. Unknown fields are ignored so producers can add their own.
// A document with a state the panel does not know is rejected as a whole: showing a guess would be
// worse than showing "no signal".
func Parse(raw []byte) (Doc, error) {
	if len(raw) > MaxBytes {
		return Doc{}, fmt.Errorf("%w: larger than %d bytes", ErrBadJSON, MaxBytes)
	}
	var w wire
	if err := json.Unmarshal(raw, &w); err != nil {
		return Doc{}, fmt.Errorf("%w: %v", ErrBadJSON, err)
	}
	if w.V != nil && *w.V != 1 {
		return Doc{}, fmt.Errorf("%w: v=%d", ErrVersion, *w.V)
	}
	if w.Items == nil {
		return Doc{}, fmt.Errorf("%w: missing items", ErrBadJSON)
	}
	if len(*w.Items) > MaxItems {
		return Doc{}, fmt.Errorf("%w: more than %d items", ErrBadJSON, MaxItems)
	}
	if w.GeneratedAt < 0 || w.Now < 0 || w.Since < 0 {
		return Doc{}, fmt.Errorf("%w: negative timestamp", ErrBadJSON)
	}
	d := Doc{GeneratedAt: w.GeneratedAt, Now: w.Now, Since: w.Since, Note: strings.TrimSpace(w.Note)}
	for i, it := range *w.Items {
		label := strings.TrimSpace(it.Label)
		if label == "" {
			return Doc{}, fmt.Errorf("%w: item %d has no label", ErrBadJSON, i)
		}
		st := State(it.State)
		if st != OK && st != Warn && st != Down {
			return Doc{}, fmt.Errorf("%w: item %q has state %q (want ok, warn or down)", ErrBadJSON, label, it.State)
		}
		d.Items = append(d.Items, Item{Label: label, State: st, Value: strings.TrimSpace(it.Value)})
	}
	return d, nil
}
