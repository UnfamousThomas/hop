package history

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"time"
)

type Entry struct {
	Target string    `json:"target"`
	Type   string    `json:"type"`
	Count  int       `json:"count"`
	Last   time.Time `json:"last"`
}

type Store struct {
	path    string
	Entries []Entry `json:"entries"`
	now     func() time.Time
}

func Open(dir string) (*Store, error) {
	s := &Store{path: filepath.Join(dir, "history.json"), now: time.Now}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}
	if err := json.Unmarshal(data, s); err != nil {

		s.Entries = nil
	}
	return s, nil
}

func (s *Store) Record(name, typ string) error {
	found := false
	for i := range s.Entries {
		if s.Entries[i].Target == name {
			s.Entries[i].Count++
			s.Entries[i].Last = s.now()
			s.Entries[i].Type = typ
			found = true
			break
		}
	}
	if !found {
		s.Entries = append(s.Entries, Entry{Target: name, Type: typ, Count: 1, Last: s.now()})
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(s.path, data, 0o644)
}

func (s *Store) Recent(typ string) []Entry {
	var out []Entry
	for _, e := range s.Entries {
		if typ == "" || e.Type == typ {
			out = append(out, e)
		}
	}
	slices.SortStableFunc(out, func(a, b Entry) int { return b.Last.Compare(a.Last) })
	return out
}

func (s *Store) Previous(typ, current string) (Entry, bool) {
	recent := s.Recent(typ)
	if current == "" && len(recent) > 0 {
		current = recent[0].Target
	}
	for _, e := range recent {
		if e.Target != current {
			return e, true
		}
	}
	return Entry{}, false
}

func (s *Store) Rank() func(name string) int {
	ranks := map[string]int{}
	for i, e := range s.Recent("") {
		ranks[e.Target] = 1000 - i + e.Count
	}
	return func(name string) int { return ranks[name] }
}
