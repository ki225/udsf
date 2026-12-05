package processor

import "github.com/ki225/udsf/internal/context"

type TimerProcessor struct {
	store *context.TimerStore
}

func NewTimerProcessor(store *context.TimerStore) *TimerProcessor {
	return &TimerProcessor{store: store}
}

func (p *TimerProcessor) Put(scope context.TimerScope, id string, timer context.Timer) bool {
	return p.store.Put(scope, id, timer)
}

func (p *TimerProcessor) Get(scope context.TimerScope, id string) (context.Timer, error) {
	return p.store.Get(scope, id)
}

func (p *TimerProcessor) Update(scope context.TimerScope, id string, update func(context.Timer) (context.Timer, bool)) error {
	return p.store.Update(scope, id, update)
}

func (p *TimerProcessor) Stop(scope context.TimerScope, id string) error {
	return p.store.Delete(scope, id)
}

func (p *TimerProcessor) Find(scope context.TimerScope, filter context.TimerFilter, stop bool) ([]string, error) {
	return p.store.Find(scope, filter, stop)
}
