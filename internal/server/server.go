package server

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"sync"
	"time"

	"github.com/mirai-cmd/go-redis-clone/internal/command"
	"github.com/mirai-cmd/go-redis-clone/internal/resp"
)

type Config struct {
	IdleTimeout  time.Duration // close clients idle this long; 0 = never
	WriteTimeout time.Duration // give up on a client that stops reading; 0 = never
	MaxClients   int           // reject connections beyond this; 0 = unlimited
}

type Server struct {
	exec command.Executor
	cfg  Config
}

func New(exec command.Executor, cfg Config) *Server {
	return &Server{exec: exec, cfg: cfg}
}

// Serve accepts connections until ctx is cancelled, then shuts down in order:
//  1. stop accepting (close the listener),
//  2. close every client connection, which ends its read loop after the
//     command in flight has been applied and logged,
//  3. wait for every connection goroutine to exit.
//
// The caller flushes and closes the AOF after Serve returns.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	stop := context.AfterFunc(ctx, func() { ln.Close() })
	defer stop()

	var (
		wg    sync.WaitGroup
		slots chan struct{} // a semaphore: one token per connected client
	)
	if s.cfg.MaxClients > 0 {
		slots = make(chan struct{}, s.cfg.MaxClients)
	}

	slog.Info("listening", "addr", ln.Addr().String())
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil || errors.Is(err, net.ErrClosed) {
				break
			}
			slog.Warn("accept failed", "err", err)
			time.Sleep(10 * time.Millisecond) // avoid a hot loop on e.g. too many open files
			continue
		}

		if slots != nil {
			select {
			case slots <- struct{}{}:
			default: // full: reject instead of queueing (backpressure)
				resp.Write(conn, resp.Error("ERR max number of clients reached"))
				conn.Close()
				continue
			}
		}

		wg.Go(func() {
			if slots != nil {
				defer func() { <-slots }()
			}
			s.handle(ctx, conn)
		})
	}

	wg.Wait()
	slog.Info("all connections closed")
	return nil
}

func (s *Server) handle(ctx context.Context, conn net.Conn) {
	// Closing the connection on shutdown unblocks a Read that would otherwise
	// wait forever. Closing is final, unlike a deadline that the read loop
	// might overwrite a moment later.
	stop := context.AfterFunc(ctx, func() { conn.Close() })
	defer stop()
	defer conn.Close()

	s.exec.AddClients(1)
	defer s.exec.AddClients(-1)

	sess := newSession(s, conn)
	slog.Debug("client connected", "remote", conn.RemoteAddr().String())
	if err := sess.serve(); err != nil && ctx.Err() == nil {
		slog.Debug("client disconnected", "remote", conn.RemoteAddr().String(), "err", err)
	}
}
