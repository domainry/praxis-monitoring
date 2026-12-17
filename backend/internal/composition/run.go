package composition

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os/signal"
	"syscall"
	"time"

	"github.com/domainry/praxis-monitoring/internal/observability"
)

const servicePort = "31951"

func Run(options Options) error {
	runtime, err := buildWithOptions(context.Background(), options)
	if err != nil {
		return err
	}
	defer runtime.Close()
	server := &http.Server{
		Addr: net.JoinHostPort(options.BindHost, servicePort), Handler: observability.WrapHTTP("praxis-monitoring", runtime.Handler),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second,
		WriteTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 32 << 10,
	}
	shutdown, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	go func() {
		<-shutdown.Done()
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(ctx)
	}()
	slog.Info("praxis-monitoring listening", "address", server.Addr)
	if err = server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}
