package sbi

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/ki225/udsf/internal/sbi/processor"
)

type Server struct {
	http      *http.Server
	processor *processor.Processor
	log       *slog.Logger
	expiry    ExpiryPolicy
	timers    *TimerService
}

func NewServer(address string, p *processor.Processor, log *slog.Logger, expiry ExpiryPolicy, timers *TimerService) *Server {
	s := &Server{processor: p, log: log, expiry: expiry, timers: timers}
	protocols := new(http.Protocols)
	protocols.SetUnencryptedHTTP2(true)
	s.http = &http.Server{
		Addr:              address,
		Handler:           s.routes(),
		Protocols:         protocols,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       time.Minute,
	}
	return s
}

func (s *Server) Run(ctx context.Context) error {
	listener, err := net.Listen("tcp", s.http.Addr)
	if err != nil {
		return err
	}
	return s.serve(ctx, listener)
}

func (s *Server) serve(ctx context.Context, listener net.Listener) error {
	s.log.Info("SBI listening", "address", listener.Addr().String())
	stopped := make(chan error, 1)
	go func() { stopped <- s.http.Serve(listener) }()

	select {
	case err := <-stopped:
		return err
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdownErr := s.http.Shutdown(shutdownCtx)
		if shutdownErr != nil {
			_ = s.http.Close()
		}
		serveErr := <-stopped
		if !errors.Is(serveErr, http.ErrServerClosed) {
			return errors.Join(shutdownErr, serveErr)
		}
		return shutdownErr
	}
}
