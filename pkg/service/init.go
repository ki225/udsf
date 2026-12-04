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
}

func NewApp(config *factory.Config, log *slog.Logger) *App {
	store := udsfcontext.NewStore()
	return &App{server: sbi.NewServer(config.Configuration.SBI.Address(), processor.New(store), log)}
}

func (a *App) Run(ctx context.Context) error {
	return a.server.Run(ctx)
}
