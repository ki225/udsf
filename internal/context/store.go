package context

import (
	"bytes"
	"crypto/rand"
	"sync"
	"time"
)

// Store owns its records. Its callers may modify inputs and returned snapshots.
type Store struct {
	mu            sync.Mutex
	records       map[RecordKey]Record
	expiryTimers  map[RecordKey]*time.Timer
	notifyExpiry  func(Record)
	notifications sync.WaitGroup
	closed        bool
}

func NewStore() *Store {
	return NewExpiringStore(nil)
}

func NewExpiringStore(notify func(Record)) *Store {
	return &Store{records: make(map[RecordKey]Record), expiryTimers: make(map[RecordKey]*time.Timer), notifyExpiry: notify}
}

func (s *Store) Close() {
	s.mu.Lock()
	s.closed = true
	for _, timer := range s.expiryTimers {
		timer.Stop()
	}
	clear(s.expiryTimers)
	s.mu.Unlock()
	s.notifications.Wait()
}

type RecordCondition func(record Record, exists bool) bool

// Mutation carries the snapshot checked inside the same lock as the write.
type Mutation struct {
	Previous    Record
	Existed     bool
	Applied     bool
	Current     Record
	TTLAdjusted bool
	TTLRejected bool
}

func (s *Store) Put(key RecordKey, record Record, condition RecordCondition) Mutation {
	return s.PutWithExpiryPolicy(key, record, condition, 0, false)
}

func (s *Store) PutWithExpiryPolicy(key RecordKey, record Record, condition RecordCondition, maxTTL time.Duration, getPrevious bool) Mutation {
	record = copyRecord(record)
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now().UTC()
	previous, exists := s.liveRecordLocked(key, now)
	result := Mutation{Previous: copyRecord(previous), Existed: exists}
	if condition != nil && !condition(previous, exists) {
		return result
	}
	if maxTTL > 0 && record.Meta.TTL != nil {
		maximum := now.Add(maxTTL)
		if record.Meta.TTL.After(maximum) {
			// TS 29.598 clauses 6.1.3.3.3.2 and 6.1.7.3: Reject an existing-Record
			// update requesting get-previous if operator policy changes the TTL.
			if getPrevious && exists {
				result.TTLRejected = true
				return result
			}
			record.Meta.TTL = &maximum
			result.TTLAdjusted = true
		}
	}
	record.Revision = rand.Text()
	record.ModifiedAt = now
	s.stopExpiryLocked(key)
	s.records[key] = record
	if record.Meta.TTL != nil && !s.closed {
		s.scheduleExpiryLocked(key, record.Revision, *record.Meta.TTL)
	}
	result.Applied = true
	result.Current = copyRecord(record)
	return result
}

func (s *Store) scheduleExpiryLocked(key RecordKey, revision string, ttl time.Time) {
	s.expiryTimers[key] = time.AfterFunc(time.Until(ttl), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.closed || s.records[key].Revision != revision {
			return
		}
		// A wall-clock adjustment can leave the record live when a timer wakes up.
		if _, live := s.liveRecordLocked(key, time.Now()); live {
			s.scheduleExpiryLocked(key, revision, ttl)
		}
	})
}

func (s *Store) Get(key RecordKey) (Record, bool) {
	s.mu.Lock()
	record, exists := s.liveRecordLocked(key, time.Now())
	s.mu.Unlock()
	return copyRecord(record), exists
}

func (s *Store) Delete(key RecordKey, condition RecordCondition) Mutation {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, exists := s.liveRecordLocked(key, time.Now())
	result := Mutation{Previous: copyRecord(previous), Existed: exists}
	if condition != nil && !condition(previous, exists) {
		return result
	}
	delete(s.records, key)
	s.stopExpiryLocked(key)
	result.Applied = true
	return result
}

// TS 29.598 clauses 6.1.6.2.3 and 6.1.5.2.1: Delete the Record at expiry
// and notify the consumer if its metadata provides a callbackReference.
func (s *Store) liveRecordLocked(key RecordKey, now time.Time) (Record, bool) {
	record, exists := s.records[key]
	if !exists || record.Meta.TTL == nil || now.Before(*record.Meta.TTL) {
		return record, exists
	}
	delete(s.records, key)
	s.stopExpiryLocked(key)
	if !s.closed && s.notifyExpiry != nil && record.Meta.CallbackReference != "" {
		s.notifications.Go(func() { s.notifyExpiry(record) })
	}
	return Record{}, false
}

func (s *Store) stopExpiryLocked(key RecordKey) {
	if timer := s.expiryTimers[key]; timer != nil {
		timer.Stop()
		delete(s.expiryTimers, key)
	}
}

func copyRecord(record Record) Record {
	result := Record{MetaID: record.MetaID, Revision: record.Revision, ModifiedAt: record.ModifiedAt, Location: record.Location}
	result.Meta.CallbackReference = record.Meta.CallbackReference
	if record.Meta.TTL != nil {
		ttl := *record.Meta.TTL
		result.Meta.TTL = &ttl
	}
	if record.Meta.Tags != nil {
		result.Meta.Tags = make(map[string][]string, len(record.Meta.Tags))
		for name, values := range record.Meta.Tags {
			result.Meta.Tags[name] = append([]string(nil), values...)
		}
	}
	for _, block := range record.Blocks {
		block.Value = bytes.Clone(block.Value)
		result.Blocks = append(result.Blocks, block)
	}
	return result
}
