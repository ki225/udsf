package context

import (
	"bytes"
	"crypto/rand"
	"sync"
	"time"
)

// Store owns its records. Its callers may modify inputs and returned snapshots.
type Store struct {
	mu      sync.RWMutex
	records map[RecordKey]Record
}

func NewStore() *Store {
	return &Store{records: make(map[RecordKey]Record)}
}

type RecordCondition func(record Record, exists bool) bool

// Mutation carries the snapshot checked inside the same lock as the write.
type Mutation struct {
	Previous Record
	Existed  bool
	Applied  bool
	Current  Record
}

func (s *Store) Put(key RecordKey, record Record, condition RecordCondition) Mutation {
	record = copyRecord(record)
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, exists := s.records[key]
	result := Mutation{Previous: copyRecord(previous), Existed: exists}
	if condition != nil && !condition(previous, exists) {
		return result
	}
	record.Revision = rand.Text()
	record.ModifiedAt = time.Now().UTC()
	s.records[key] = record
	result.Applied = true
	result.Current = copyRecord(record)
	return result
}

func (s *Store) Get(key RecordKey) (Record, bool) {
	s.mu.RLock()
	record, exists := s.records[key]
	s.mu.RUnlock()
	return copyRecord(record), exists
}

func (s *Store) Delete(key RecordKey, condition RecordCondition) Mutation {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, exists := s.records[key]
	result := Mutation{Previous: copyRecord(previous), Existed: exists}
	if condition != nil && !condition(previous, exists) {
		return result
	}
	delete(s.records, key)
	result.Applied = true
	return result
}

func copyRecord(record Record) Record {
	result := Record{MetaID: record.MetaID, Revision: record.Revision, ModifiedAt: record.ModifiedAt}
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
