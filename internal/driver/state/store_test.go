package state

import (
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
)

func TestStoreRoundTrip(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}

	if _, ok, err := s.Get("gitea"); err != nil || ok {
		t.Fatalf("Get on empty store: ok=%v err=%v", ok, err)
	}

	rec := Record{Name: "gitea", Kind: "docker", DataDir: "/data/gitea"}
	if err := s.Set(rec); err != nil {
		t.Fatalf("Set: %v", err)
	}

	got, ok, err := s.Get("gitea")
	if err != nil || !ok {
		t.Fatalf("Get: ok=%v err=%v", ok, err)
	}
	if got.Kind != "docker" || got.DataDir != "/data/gitea" {
		t.Errorf("Get = %+v, want %+v", got, rec)
	}

	list, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].Name != "gitea" {
		t.Errorf("List = %+v, want one record named gitea", list)
	}

	if err := s.Delete("gitea"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, ok, _ := s.Get("gitea"); ok {
		t.Error("record still present after Delete")
	}
}

func TestStorePersistsAcrossOpens(t *testing.T) {
	root := t.TempDir()
	s1, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := s1.Set(Record{Name: "redis", Kind: "docker"}); err != nil {
		t.Fatalf("Set: %v", err)
	}

	s2, err := Open(root)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	got, ok, err := s2.Get("redis")
	if err != nil || !ok || got.Kind != "docker" {
		t.Fatalf("Get after reopen: ok=%v err=%v got=%+v", ok, err, got)
	}
}

func TestDeleteMissingIsNoop(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := s.Delete("nope"); err != nil {
		t.Errorf("Delete missing: %v", err)
	}
}

func TestCleanupRemovesEmptyStoreAndDataRoot(t *testing.T) {
	root := filepath.Join(t.TempDir(), "data")
	s, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if err := s.Set(Record{Name: "redis"}); err != nil {
		t.Fatalf("Set: %v", err)
	}
	if err := s.Cleanup(); err != nil {
		t.Fatalf("Cleanup with records: %v", err)
	}
	if _, err := os.Stat(root); err != nil {
		t.Fatalf("Cleanup must keep a store that still has records: %v", err)
	}
	if err := s.Delete("redis"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if err := s.Cleanup(); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Errorf("data root should be gone, stat err = %v", err)
	}
}

func TestCleanupKeepsForeignFiles(t *testing.T) {
	root := t.TempDir()
	s, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	keep := filepath.Join(root, "manifest.yaml")
	if err := os.WriteFile(keep, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := s.Cleanup(); err != nil {
		t.Fatalf("Cleanup: %v", err)
	}
	if _, err := os.Stat(keep); err != nil {
		t.Errorf("foreign file must survive: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "state")); !os.IsNotExist(err) {
		t.Errorf("empty state dir should be gone, stat err = %v", err)
	}
}

func TestSaveLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	for _, name := range []string{"gitea", "redis", "kafka"} {
		if err := s.Set(Record{Name: name, Kind: "docker"}); err != nil {
			t.Fatalf("Set(%s): %v", name, err)
		}
	}

	stateDir := filepath.Join(dir, "state")
	entries, err := os.ReadDir(stateDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "state.json" && e.Name() != "state.json.lock" {
			t.Errorf("leftover file after atomic write: %s", e.Name())
		}
	}
}

func TestConcurrentSetsLoseNoRecords(t *testing.T) {
	s, err := Open(t.TempDir())
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	const n = 20
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			name := "rec-" + strconv.Itoa(i)
			if err := s.Set(Record{Name: name, Kind: "docker"}); err != nil {
				t.Errorf("Set(%s): %v", name, err)
			}
		}(i)
	}
	wg.Wait()

	recs, err := s.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(recs) != n {
		t.Errorf("List returned %d records, want %d (lost update)", len(recs), n)
	}
}
