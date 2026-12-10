package history

import (
	"testing"
	"time"
)

func TestRecordAndPrevious(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	clock := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s.now = func() time.Time { clock = clock.Add(time.Minute); return clock }

	for _, e := range []struct{ name, typ string }{{"a", "kube"}, {"b", "ssh"}, {"c", "kube"}, {"a", "kube"}} {
		if err := s.Record(e.name, e.typ); err != nil {
			t.Fatal(err)
		}
	}

	// Reload to prove persistence.
	s, err = Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Recent("")[0]; got.Target != "a" || got.Count != 2 {
		t.Errorf("latest = %+v", got)
	}
	if got, ok := s.Previous("", ""); !ok || got.Target != "c" {
		t.Errorf("Previous = %+v, %v; want c", got, ok)
	}
	if got, ok := s.Previous("kube", "c"); !ok || got.Target != "a" {
		t.Errorf("Previous(kube, current c) = %+v, %v; want a", got, ok)
	}
	if got, ok := s.Previous("ssh", ""); ok {
		t.Errorf("only one ssh entry, got previous %+v", got)
	}
	if rank := s.Rank(); rank("a") <= rank("c") || rank("zzz") != 0 {
		t.Errorf("ranks: a=%d c=%d zzz=%d", rank("a"), rank("c"), rank("zzz"))
	}
}

func TestCorruptHistoryIsIgnored(t *testing.T) {
	dir := t.TempDir()
	s, _ := Open(dir)
	if err := s.Record("a", "kube"); err != nil {
		t.Fatal(err)
	}
	if err := writeFile(s.path, "{not json"); err != nil {
		t.Fatal(err)
	}
	s, err := Open(dir)
	if err != nil || len(s.Entries) != 0 {
		t.Fatalf("Open = %v, entries %v", err, s.Entries)
	}
}
