package processor

import "github.com/ki225/udsf/internal/context"

type Processor struct {
	store *context.Store
}

func New(store *context.Store) *Processor {
	return &Processor{store: store}
}

func (p *Processor) PutRecord(key context.RecordKey, record context.Record) (context.Record, bool) {
	return p.store.Put(key, record)
}

func (p *Processor) GetRecord(key context.RecordKey) (context.Record, bool) {
	return p.store.Get(key)
}

func (p *Processor) DeleteRecord(key context.RecordKey) (context.Record, bool) {
	return p.store.Delete(key)
}
