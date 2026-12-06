package command

import "github.com/mirai-cmd/go-redis-clone/internal/resp"

// Loop is the alternative to the mutex: one goroutine owns the Engine and
// runs commands sent to it over a channel. This is closer to Redis's real
// design (a single-threaded event loop). Nothing is shared, so nothing needs
// a lock; ordering comes from the channel instead.
type Loop struct {
	*Engine // embedded: AddClients and Replay are promoted from Engine
	reqs    chan request
}

type request struct {
	args  []string
	reply chan resp.Value
}

var _ Executor = (*Loop)(nil)

// NewLoop starts the executor goroutine. Call Close to stop it.
func NewLoop(e *Engine) *Loop {
	l := &Loop{Engine: e, reqs: make(chan request)}
	go l.run()
	return l
}

func (l *Loop) run() {
	for req := range l.reqs {
		req.reply <- l.Engine.execute(req.args)
	}
}

// Execute shadows Engine.Execute: instead of locking, it hands the command
// to the loop goroutine and waits for the answer.
func (l *Loop) Execute(args []string) resp.Value {
	reply := make(chan resp.Value, 1) // buffered so the loop never blocks on a reply
	l.reqs <- request{args: args, reply: reply}
	return <-reply
}

// Close stops the loop. No Execute calls may happen after Close.
func (l *Loop) Close() { close(l.reqs) }
