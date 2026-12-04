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
}

func NewApp(config *factory.Config, log *slog.Logger) *App {
	settings := config.Configuration.RecordExpiry
	policy := sbi.ExpiryPolicy{MaxTTL: settings.MaxTTL, CallbackOrigins: settings.CallbackOrigins}
	store := udsfcontext.NewExpiringStore(sbi.NewExpiryNotifier(log))
	return &App{store: store, server: sbi.NewServer(config.Configuration.SBI.Address(), processor.New(store), log, policy)}
}

func (a *App) Run(ctx context.Context) error {
	defer a.store.Close()
	return a.server.Run(ctx)
}
