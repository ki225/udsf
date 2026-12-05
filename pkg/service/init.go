package service

import (
	"context"
	"log/slog"

	udsfcontext "github.com/ki225/udsf/internal/context"
	"github.com/ki225/udsf/internal/sbi"
	"github.com/ki225/udsf/internal/sbi/processor"
	"github.com/ki225/udsf/pkg/factory"
)

type App struct {
	server *sbi.Server
	store  *udsfcontext.Store
	timers *udsfcontext.TimerStore
}

func NewApp(config *factory.Config, log *slog.Logger) *App {
	settings := config.Configuration.RecordExpiry
	policy := sbi.ExpiryPolicy{MaxTTL: settings.MaxTTL, CallbackOrigins: settings.CallbackOrigins}
	store := udsfcontext.NewExpiringStore(sbi.NewExpiryNotifier(log))
	timers := udsfcontext.NewTimerStore(sbi.NewTimerNotifier(log))
	timerService := sbi.NewTimerService(processor.NewTimerProcessor(timers), config.Configuration.Timer.CallbackOrigins)
	return &App{store: store, timers: timers, server: sbi.NewServer(config.Configuration.SBI.Address(), processor.New(store), log, policy, timerService)}
}

func (a *App) Run(ctx context.Context) error {
	defer a.store.Close()
	defer a.timers.Close()
	return a.server.Run(ctx)
}
