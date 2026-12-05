package processor

import "github.com/ki225/udsf/internal/context"

type Processor struct {
	store *context.Store
}

func New(store *context.Store) *Processor {
	return &Processor{store: store}
}

func (p *Processor) PutRecord(key context.RecordKey, record context.Record, condition context.RecordCondition) context.Mutation {
	return p.store.Put(key, record, condition)
}

func (p *Processor) GetRecord(key context.RecordKey) (context.Record, bool) {
	return p.store.Get(key)
}

func (p *Processor) DeleteRecord(key context.RecordKey, condition context.RecordCondition) context.Mutation {
	return p.store.Delete(key, condition)
}
