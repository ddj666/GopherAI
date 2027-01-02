package app

import (
	"context"
	"errors"
	"net/http"
	"time"
)

func serve(ctx context.Context, server *http.Server) error {
	stopped := make(chan error, 1)
	go func() { stopped <- server.ListenAndServe() }()

	var listenErr error
	select {
	case listenErr = <-stopped:
	case <-ctx.Done():
	}

	// Let chat requests finish within their own generation and save deadlines.
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 2*time.Minute+15*time.Second)
	defer cancel()
	shutdownErr := server.Shutdown(shutdownCtx)
	if shutdownErr != nil {
		shutdownErr = errors.Join(shutdownErr, server.Close())
	}
	if errors.Is(listenErr, http.ErrServerClosed) {
		listenErr = nil
	}
	return errors.Join(listenErr, shutdownErr)
}
