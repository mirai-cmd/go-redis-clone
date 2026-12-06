package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"os"
	"os/signal"
	"runtime/pprof"
	"sync"
	"syscall"
	"time"

	"github.com/mirai-cmd/go-redis-clone/internal/aof"
	"github.com/mirai-cmd/go-redis-clone/internal/command"
	"github.com/mirai-cmd/go-redis-clone/internal/server"
	"github.com/mirai-cmd/go-redis-clone/internal/store"
)

type config struct {
	addr        string
	aofPath     string
	fsync       string
	maxKeys     int
	maxClients  int
	idleTimeout time.Duration
	executor    string
	cpuProfile  string
	verbose     bool
}

func main() {
	var cfg config
	flag.StringVar(&cfg.addr, "addr", "127.0.0.1:6379", "address to listen on")
	flag.StringVar(&cfg.aofPath, "aof", "appendonly.aof", "append-only file path (empty disables persistence)")
	flag.StringVar(&cfg.fsync, "appendfsync", "everysec", "fsync policy: always, everysec or no")
	flag.IntVar(&cfg.maxKeys, "maxkeys", 1_000_000, "maximum number of keys")
	flag.IntVar(&cfg.maxClients, "maxclients", 10_000, "maximum number of connected clients")
	flag.DurationVar(&cfg.idleTimeout, "timeout", 0, "close clients idle for this long (0 = never)")
	flag.StringVar(&cfg.executor, "executor", "mutex", "command executor: mutex or loop")
	flag.StringVar(&cfg.cpuProfile, "cpuprofile", "", "write a CPU profile to this file")
	flag.BoolVar(&cfg.verbose, "v", false, "debug logging")
	flag.Parse()

	if cfg.verbose {
		slog.SetLogLoggerLevel(slog.LevelDebug)
	}
	if err := run(cfg); err != nil {
		slog.Error("server failed", "err", err)
		os.Exit(1)
	}
}

// run wires everything together. Deferred calls run in reverse order, which
// gives the shutdown order we need: the server drains first (Serve returns),
// then background goroutines stop, then the AOF is flushed and closed last.
func run(cfg config) error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if cfg.cpuProfile != "" {
		f, err := os.Create(cfg.cpuProfile)
		if err != nil {
			return err
		}
		defer f.Close()
		if err := pprof.StartCPUProfile(f); err != nil {
			return err
		}
		defer pprof.StopCPUProfile()
	}

	kv := store.NewStore(cfg.maxKeys)

	var log *aof.AOF
	if cfg.aofPath != "" {
		policy, err := aof.ParseFsyncPolicy(cfg.fsync)
		if err != nil {
			return err
		}
		if log, err = aof.New(cfg.aofPath, policy); err != nil {
			return fmt.Errorf("opening aof: %w", err)
		}
		defer func() {
			if err := log.Close(); err != nil {
				slog.Error("closing aof", "err", err)
			}
			slog.Info("aof flushed and closed")
		}()
	}

	engine := command.NewEngine(kv, log)
	start := time.Now()
	if err := engine.Replay(); err != nil {
		return fmt.Errorf("replaying aof: %w", err)
	}
	slog.Info("loaded data", "keys", kv.Len(), "took", time.Since(start))

	var exec command.Executor = engine
	if cfg.executor == "loop" {
		loop := command.NewLoop(engine)
		defer loop.Close()
		exec = loop
	}

	// Active expiry: sample-free version of Redis's background expire cycle.
	var bg sync.WaitGroup
	defer bg.Wait()
	bg.Go(func() { kv.StartExpiration(ctx, time.Second) })

	ln, err := net.Listen("tcp", cfg.addr)
	if err != nil {
		return err
	}
	srv := server.New(exec, server.Config{
		IdleTimeout:  cfg.idleTimeout,
		WriteTimeout: 10 * time.Second,
		MaxClients:   cfg.maxClients,
	})
	slog.Info("starting", "executor", cfg.executor, "aof", cfg.aofPath, "appendfsync", cfg.fsync)
	err = srv.Serve(ctx, ln)
	slog.Info("shutting down")
	return err
}
