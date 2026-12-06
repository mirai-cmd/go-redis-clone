package store

import (
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"
)

func set(t *testing.T, s *Store, key, value string) {
	t.Helper()
	if err := s.Set(key, String(value), time.Time{}); err != nil {
		t.Fatalf("Set(%q) failed: %v", key, err)
	}
}

func getString(t *testing.T, s *Store, key string) string {
	t.Helper()
	v, ok, err := GetAs[String](s, key)
	if err != nil || !ok {
		t.Fatalf("GetAs(%q) = ok %v, err %v", key, ok, err)
	}
	return string(v)
}

func TestSetAndGet(t *testing.T) {
	s := NewStore(2)
	set(t, s, "name", "golang")
	if got := getString(t, s, "name"); got != "golang" {
		t.Errorf("expected golang, got %s", got)
	}
}

func TestOverwrite(t *testing.T) {
	s := NewStore(1)
	set(t, s, "name", "python")
	set(t, s, "name", "golang")

	if got := getString(t, s, "name"); got != "golang" {
		t.Errorf("expected golang, got %s", got)
	}
	if s.Len() != 1 {
		t.Errorf("expected length 1, got %d", s.Len())
	}
}

func TestMissingKey(t *testing.T) {
	s := NewStore(2)
	if _, ok := s.Get("missing"); ok {
		t.Error("expected missing key")
	}
}

func TestWrongType(t *testing.T) {
	s := NewStore(2)
	if err := s.Set("list", &List{}, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := GetAs[String](s, "list"); !errors.Is(err, ErrWrongType) {
		t.Errorf("expected ErrWrongType, got %v", err)
	}
}

func TestDelete(t *testing.T) {
	s := NewStore(2)
	set(t, s, "name", "golang")

	if !s.Delete("name") {
		t.Error("expected key to be deleted")
	}
	if s.Len() != 0 {
		t.Errorf("expected empty store, got %d keys", s.Len())
	}
	if s.Delete("missing") {
		t.Error("deleting a missing key should report false")
	}
}

func TestMaxCapacity(t *testing.T) {
	s := NewStore(1)
	set(t, s, "key1", "value1")

	if err := s.Set("key2", String("value2"), time.Time{}); !errors.Is(err, ErrFull) {
		t.Errorf("expected ErrFull, got %v", err)
	}
	if s.Len() != 1 {
		t.Errorf("expected length 1, got %d", s.Len())
	}
}

func TestKeys(t *testing.T) {
	s := NewStore(3)
	for _, key := range []string{"c", "a", "b"} {
		set(t, s, key, "value")
	}
	if got := s.Keys(); !slices.Equal(got, []string{"a", "b", "c"}) {
		t.Errorf("got %v", got)
	}
}

func TestConcurrentAccess(t *testing.T) {
	s := NewStore(100)
	var wg sync.WaitGroup

	for i := range 100 {
		wg.Go(func() {
			key := fmt.Sprintf("key-%d", i)
			if err := s.Set(key, String("value"), time.Time{}); err != nil {
				t.Errorf("Set failed: %v", err)
				return
			}
			if _, ok := s.Get(key); !ok {
				t.Errorf("Get(%q) missing", key)
			}
		})
	}
	wg.Wait()

	if s.Len() != 100 {
		t.Errorf("expected 100 keys, got %d", s.Len())
	}
}

func TestDeleteExpired(t *testing.T) {
	s := NewStore(10)
	s.data["expired"] = Entry{Value: String("old"), ExpiresAt: time.Now().Add(-time.Second)}
	s.data["active"] = Entry{Value: String("new"), ExpiresAt: time.Now().Add(time.Hour)}
	s.data["permanent"] = Entry{Value: String("forever")}

	if removed := s.DeleteExpired(); removed != 1 {
		t.Errorf("expected 1 removed key, got %d", removed)
	}
	if len(s.data) != 2 {
		t.Errorf("expected 2 remaining keys, got %d", len(s.data))
	}
}

func TestSetWithExpiredKeys(t *testing.T) {
	s := NewStore(2)
	set(t, s, "a", "10")
	set(t, s, "b", "20")

	// The store is physically full, but "a" has expired, so "c" fits.
	entry := s.data["a"]
	entry.ExpiresAt = time.Now().Add(-time.Second)
	s.data["a"] = entry

	set(t, s, "c", "30")

	if _, exists := s.data["a"]; exists {
		t.Error("expected expired key a to be removed")
	}
	if got := getString(t, s, "b"); got != "20" {
		t.Errorf("expected b=20, got %q", got)
	}
	if got := getString(t, s, "c"); got != "30" {
		t.Errorf("expected c=30, got %q", got)
	}
	if got := s.Len(); got != 2 {
		t.Errorf("expected length 2, got %d", got)
	}
}

func TestUpdateKeepsTTL(t *testing.T) {
	s := NewStore(2)
	at := time.Now().Add(time.Hour)
	if err := s.Set("n", String("1"), at); err != nil {
		t.Fatal(err)
	}
	if err := s.Update("n", String("2")); err != nil {
		t.Fatal(err)
	}
	if !s.ExpiresAt("n").Equal(at) {
		t.Error("Update should keep the TTL")
	}
}

func TestListRange(t *testing.T) {
	l := &List{}
	l.PushRight("a", "b", "c", "d")
	tests := []struct {
		start, stop int
		want        []string
	}{
		{0, -1, []string{"a", "b", "c", "d"}},
		{1, 2, []string{"b", "c"}},
		{-2, -1, []string{"c", "d"}},
		{0, 100, []string{"a", "b", "c", "d"}},
		{3, 1, []string{}},
		{-100, 0, []string{"a"}},
	}
	for _, tt := range tests {
		if got := l.Range(tt.start, tt.stop); !slices.Equal(got, tt.want) {
			t.Errorf("Range(%d, %d) = %v, want %v", tt.start, tt.stop, got, tt.want)
		}
	}
}
