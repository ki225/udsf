package context

import (
	"bytes"
	"sync"
)

// Store owns its records. Its callers may modify inputs and returned snapshots.
type Store struct {
	mu      sync.RWMutex
	records map[RecordKey]Record
}

func NewStore() *Store {
	return &Store{records: make(map[RecordKey]Record)}
}

func (s *Store) Put(key RecordKey, record Record) (Record, bool) {
	record = copyRecord(record)
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, exists := s.records[key]
	s.records[key] = record
	return copyRecord(previous), exists
}

func (s *Store) Get(key RecordKey) (Record, bool) {
	s.mu.RLock()
	record, exists := s.records[key]
	s.mu.RUnlock()
	return copyRecord(record), exists
}

func (s *Store) Delete(key RecordKey) (Record, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	previous, exists := s.records[key]
	delete(s.records, key)
	return copyRecord(previous), exists
}

func copyRecord(record Record) Record {
	result := Record{MetaID: record.MetaID}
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
