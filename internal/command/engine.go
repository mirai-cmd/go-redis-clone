package command

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/mirai-cmd/go-redis-clone/internal/aof"
	"github.com/mirai-cmd/go-redis-clone/internal/resp"
	"github.com/mirai-cmd/go-redis-clone/internal/store"
)

// Executor runs commands. Engine (mutex) and Loop (single goroutine) both
// implement it, so the server does not care which one it gets.
type Executor interface {
	Execute(args []string) resp.Value
	// AddClients adjusts the connected-clients counter reported by INFO.
	AddClients(delta int64)
}

// Engine executes commands one at a time.
//
// The Store is already thread-safe, but only per operation. A command like
// INCR is a read followed by a write; two clients running it concurrently
// could both read 5 and both write 6. Redis avoids this by running commands
// one after another, and so does the Engine, by holding mu for the whole
// command (including appending it to the AOF, so log order = apply order).
type Engine struct {
	mu    sync.Mutex
	store *store.Store
	aof   *aof.AOF // nil disables persistence

	started   time.Time
	processed int          // guarded by mu (or owned by the Loop goroutine)
	clients   atomic.Int64 // updated by connection goroutines without mu
}

var _ Executor = (*Engine)(nil) // compile-time interface check

func NewEngine(s *store.Store, a *aof.AOF) *Engine {
	return &Engine{store: s, aof: a, started: time.Now()}
}

// Execute runs one command. Pointer receivers matter: every goroutine must
// share the same Engine and the same mutex. A value receiver would copy it.
func (e *Engine) Execute(args []string) resp.Value {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.execute(args)
}

func (e *Engine) AddClients(delta int64) { e.clients.Add(delta) }

// Replay rebuilds the store from the AOF. It goes through apply, which never
// writes to the AOF, so replaying does not duplicate the log.
func (e *Engine) Replay() error {
	if e.aof == nil {
		return nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.aof.Replay(func(args []string) error {
		if reply, _ := e.apply(args); reply.IsError() {
			return fmt.Errorf("%s", reply.Str)
		}
		return nil
	})
}

// execute runs a command and persists it. The caller must have serialized
// access (holding e.mu, or running on the Loop goroutine).
//
// Log only after a command succeeded ("apply then log"): we need the result
// to know whether anything changed and what absolute TTL was chosen.
// Nobody sees the reply until the log write returns, so a client never gets
// an acknowledgement for a write that is not in the AOF.
func (e *Engine) execute(args []string) resp.Value {
	reply, record := e.apply(args)
	if record != nil && e.aof != nil {
		if err := e.aof.Append(record); err != nil {
			return ErrorReply(fmt.Errorf("persistence failed: %w", err))
		}
	}
	return reply
}

// apply runs a command against the store without touching the AOF. It returns
// the reply and the record to persist (nil when there is nothing to log).
func (e *Engine) apply(args []string) (resp.Value, []string) {
	spec, err := lookup(args)
	if err != nil {
		return ErrorReply(err), nil
	}
	e.processed++

	call := &Call{Args: args}
	if spec.IsWrite {
		call.Log = args
	}
	reply, err := spec.Handler(e, call)
	if err != nil {
		return ErrorReply(err), nil
	}
	return reply, call.Log
}
