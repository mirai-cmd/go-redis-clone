package store

import (
	"errors"
	"slices"
	"sync"
	"time"
)

var (
	// ErrWrongType is returned when a key holds a different type than the command expects.
	ErrWrongType = errors.New("Operation against a key holding the wrong kind of value")
	// ErrFull is returned when inserting a new key into a store at capacity.
	ErrFull = errors.New("max number of keys reached")
)

type Entry struct {
	Value     Value
	ExpiresAt time.Time // zero means no expiry
}

func (e Entry) IsExpired() bool {
	return !e.ExpiresAt.IsZero() && !time.Now().Before(e.ExpiresAt)
}

// Store is a thread-safe keyspace. Its mutex protects the map itself;
// command-level atomicity (read-modify-write) is the Engine's job.
type Store struct {
	mu   sync.RWMutex
	data map[string]Entry
	max  int
}

func NewStore(maxSize int) *Store {
	return &Store{
		data: make(map[string]Entry),
		max:  maxSize,
	}
}

// lookup returns the live entry for key, lazily deleting it if expired.
// Callers must hold s.mu for writing.
func (s *Store) lookup(key string) (Entry, bool) {
	entry, ok := s.data[key]
	if ok && entry.IsExpired() {
		delete(s.data, key)
		return Entry{}, false
	}
	return entry, ok
}

func (s *Store) Get(key string) (Value, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.lookup(key)
	return entry.Value, ok
}

// GetAs returns the value at key as type T. ok is false if the key is
// missing; err is ErrWrongType if it holds another type.
// (A generic function, because Go methods cannot have type parameters.)
func GetAs[T Value](s *Store, key string) (v T, ok bool, err error) {
	raw, ok := s.Get(key)
	if !ok {
		return v, false, nil
	}
	v, ok = raw.(T)
	if !ok {
		return v, false, ErrWrongType
	}
	return v, true, nil
}

// Set stores v at key with the given expiry (zero = none), replacing any old value and TTL.
func (s *Store) Set(key string, v Value, expiresAt time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.put(key, Entry{Value: v, ExpiresAt: expiresAt})
}

// Update replaces the value at key but keeps its TTL (like INCR or LPUSH in Redis).
func (s *Store) Update(key string, v Value) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, _ := s.lookup(key)
	entry.Value = v
	return s.put(key, entry)
}

// put writes entry, enforcing the key limit. Callers must hold s.mu.
func (s *Store) put(key string, entry Entry) error {
	if _, exists := s.lookup(key); !exists && len(s.data) >= s.max {
		s.deleteExpired()
		if len(s.data) >= s.max {
			return ErrFull
		}
	}
	s.data[key] = entry
	return nil
}

func (s *Store) Delete(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, exists := s.lookup(key)
	delete(s.data, key)
	return exists
}

func (s *Store) Exists(key string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	_, exists := s.lookup(key)
	return exists
}

// ExpireAt sets an absolute expiry time. A time in the past deletes the key.
// It reports whether the key existed.
func (s *Store) ExpireAt(key string, at time.Time) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.lookup(key)
	if !ok {
		return false
	}
	if !time.Now().Before(at) {
		delete(s.data, key)
		return true
	}
	entry.ExpiresAt = at
	s.data[key] = entry
	return true
}

// TTL returns the remaining seconds, -1 if the key has no expiry, -2 if it does not exist.
func (s *Store) TTL(key string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.lookup(key)
	switch {
	case !ok:
		return -2
	case entry.ExpiresAt.IsZero():
		return -1
	default:
		return int(time.Until(entry.ExpiresAt).Round(time.Second).Seconds())
	}
}

// ExpiresAt returns the key's expiry time (zero if none or missing).
func (s *Store) ExpiresAt(key string) time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, _ := s.lookup(key)
	return entry.ExpiresAt
}

// Keys returns the sorted names of all live keys.
func (s *Store) Keys() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	keys := make([]string, 0, len(s.data))
	for k, entry := range s.data {
		if !entry.IsExpired() {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return keys
}

func (s *Store) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.data)
}

// DeleteExpired removes every expired key and returns how many were removed.
func (s *Store) DeleteExpired() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deleteExpired()
}

func (s *Store) deleteExpired() int {
	n := 0
	for key, entry := range s.data {
		if entry.IsExpired() {
			delete(s.data, key)
			n++
		}
	}
	return n
}
