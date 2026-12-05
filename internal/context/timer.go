package context

import (
	"errors"
	"slices"
	"sort"
	"sync"
	"time"
)

type Timer struct {
	TimerID           string              `json:"timerId,omitempty"`
	Expires           time.Time           `json:"expires"`
	MetaTags          map[string][]string `json:"metaTags,omitempty"`
	CallbackReference string              `json:"callbackReference,omitempty"`
	DeleteAfter       *uint32             `json:"deleteAfter,omitempty"`
}

type TimerScope struct {
	RealmID   string
	StorageID string
}

type TimerFilter struct {
	ExpiredOnly bool
	Tag         *TimerTagComparison
}

type TimerTagComparison struct {
	Name  string
	Value string
}

var (
	ErrTimerRealmNotFound   = errors.New("timer realm does not exist")
	ErrTimerStorageNotFound = errors.New("timer storage does not exist")
	ErrTimerNotFound        = errors.New("timer does not exist")
)

type TimerStore struct {
	mu            sync.Mutex
	realms        map[string]map[string]map[string]*timerEntry
	notify        func(Timer)
	notifications sync.WaitGroup
	closed        bool
}

type timerEntry struct {
	value   Timer
	job     *time.Timer
	expired bool
}

func NewTimerStore(notify func(Timer)) *TimerStore {
	return &TimerStore{realms: make(map[string]map[string]map[string]*timerEntry), notify: notify}
}

func (s *TimerStore) Close() {
	s.mu.Lock()
	s.closed = true
	for _, realm := range s.realms {
		for _, storage := range realm {
			for _, entry := range storage {
				if entry.job != nil {
					entry.job.Stop()
				}
			}
		}
	}
	clear(s.realms)
	s.mu.Unlock()
	s.notifications.Wait()
}

func (s *TimerStore) Put(scope TimerScope, id string, timer Timer) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	storage := s.ensureStorage(scope)
	now := time.Now()
	existed := s.advance(storage, id, now)
	if existed {
		s.remove(storage, id)
	}
	storage[id] = &timerEntry{value: copyTimer(timer)}
	s.advance(storage, id, now)
	return !existed
}

func (s *TimerStore) Get(scope TimerScope, id string) (Timer, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	storage, err := s.storage(scope)
	if err != nil {
		return Timer{}, err
	}
	if !s.advance(storage, id, time.Now()) {
		return Timer{}, ErrTimerNotFound
	}
	return copyTimer(storage[id].value), nil
}

func (s *TimerStore) Update(scope TimerScope, id string, update func(Timer) (Timer, bool)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	storage, err := s.storage(scope)
	if err != nil {
		return err
	}
	if !s.advance(storage, id, time.Now()) {
		return ErrTimerNotFound
	}
	entry := storage[id]
	timer, changed := update(copyTimer(entry.value))
	if changed {
		s.remove(storage, id)
		storage[id] = &timerEntry{value: copyTimer(timer), expired: entry.expired && entry.value.Expires.Equal(timer.Expires)}
		s.advance(storage, id, time.Now())
	}
	return nil
}

func (s *TimerStore) Delete(scope TimerScope, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	storage, err := s.storage(scope)
	if err != nil {
		return err
	}
	if !s.advance(storage, id, time.Now()) {
		return ErrTimerNotFound
	}
	s.remove(storage, id)
	return nil
}

func (s *TimerStore) Find(scope TimerScope, filter TimerFilter, remove bool) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	storage, err := s.storage(scope)
	if err != nil {
		return nil, err
	}
	now := time.Now()
	var ids []string
	for id := range storage {
		if !s.advance(storage, id, now) {
			continue
		}
		entry := storage[id]
		if filter.ExpiredOnly && !entry.value.Expires.Before(now) {
			continue
		}
		if filter.Tag != nil && !slices.Contains(entry.value.MetaTags[filter.Tag.Name], filter.Tag.Value) {
			continue
		}
		ids = append(ids, id)
		if remove {
			s.remove(storage, id)
		}
	}
	sort.Strings(ids)
	return ids, nil
}

func (s *TimerStore) storage(scope TimerScope) (map[string]*timerEntry, error) {
	realm, exists := s.realms[scope.RealmID]
	if !exists {
		return nil, ErrTimerRealmNotFound
	}
	storage, exists := realm[scope.StorageID]
	if !exists {
		return nil, ErrTimerStorageNotFound
	}
	return storage, nil
}

func (s *TimerStore) ensureStorage(scope TimerScope) map[string]*timerEntry {
	realm := s.realms[scope.RealmID]
	if realm == nil {
		realm = make(map[string]map[string]*timerEntry)
		s.realms[scope.RealmID] = realm
	}
	storage := realm[scope.StorageID]
	if storage == nil {
		storage = make(map[string]*timerEntry)
		realm[scope.StorageID] = storage
	}
	return storage
}

func (s *TimerStore) remove(storage map[string]*timerEntry, id string) {
	if job := storage[id].job; job != nil {
		job.Stop()
	}
	delete(storage, id)
}

// advance applies due transitions under the store lock before answering a request.
func (s *TimerStore) advance(storage map[string]*timerEntry, id string, now time.Time) bool {
	entry := storage[id]
	if entry == nil {
		return false
	}
	deadline := entry.value.Expires
	if !now.Before(deadline) {
		if !entry.expired {
			if entry.job != nil {
				entry.job.Stop()
				entry.job = nil
			}
			entry.expired = true
			s.notifyExpired(id, entry.value)
		}
		if entry.value.DeleteAfter != nil {
			deadline = deadline.Add(time.Duration(*entry.value.DeleteAfter) * time.Second)
		}
		if !now.Before(deadline) {
			s.remove(storage, id)
			return false
		}
	}
	if entry.job == nil && !s.closed {
		var job *time.Timer
		job = time.AfterFunc(time.Until(deadline), func() {
			s.mu.Lock()
			defer s.mu.Unlock()
			if s.closed || storage[id] != entry || entry.job != job {
				return
			}
			entry.job = nil
			s.advance(storage, id, time.Now())
		})
		entry.job = job
	}
	return true
}

func (s *TimerStore) notifyExpired(id string, timer Timer) {
	if s.notify == nil || timer.CallbackReference == "" || s.closed {
		return
	}
	timer = copyTimer(timer)
	timer.TimerID = id
	s.notifications.Go(func() { s.notify(timer) })
}

func copyTimer(timer Timer) Timer {
	snapshot := timer
	if timer.DeleteAfter != nil {
		value := *timer.DeleteAfter
		snapshot.DeleteAfter = &value
	}
	if timer.MetaTags != nil {
		snapshot.MetaTags = make(map[string][]string, len(timer.MetaTags))
		for name, values := range timer.MetaTags {
			snapshot.MetaTags[name] = slices.Clone(values)
		}
	}
	return snapshot
}
