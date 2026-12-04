package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/ki225/udsf/internal/logger"
	"github.com/ki225/udsf/pkg/factory"
	"github.com/ki225/udsf/pkg/service"
)

func main() {
	configPath := flag.String("config", factory.DefaultConfigPath, "UDSF configuration file")
	flag.Parse()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx, *configPath); err != nil {
		stop()
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(ctx context.Context, path string) error {
	config, err := factory.ReadConfig(path)
	if err != nil {
		return err
	}
	level, err := config.Logger.LogLevel()
	if err != nil {
		return err
	}
	return service.NewApp(config, logger.New(*config.Logger.Enable, level)).Run(ctx)
}
