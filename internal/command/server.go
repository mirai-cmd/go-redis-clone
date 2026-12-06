package command

import (
	"fmt"
	"strings"
	"time"

	"github.com/mirai-cmd/go-redis-clone/internal/resp"
)

func ping(e *Engine, c *Call) (resp.Value, error) {
	switch len(c.Args) {
	case 1:
		return resp.SimpleString("PONG"), nil
	case 2:
		return resp.BulkString(c.Args[1]), nil
	default:
		return resp.Value{}, &ArityError{Command: "ping"}
	}
}

func echo(e *Engine, c *Call) (resp.Value, error) {
	return resp.BulkString(c.Args[1]), nil
}

func dbsize(e *Engine, c *Call) (resp.Value, error) {
	return resp.Integer(e.store.Len()), nil
}

func info(e *Engine, c *Call) (resp.Value, error) {
	aofEnabled := 0
	if e.aof != nil {
		aofEnabled = 1
	}
	var b strings.Builder
	fmt.Fprintf(&b, "# Server\r\nredis_version:go-redis-clone\r\nuptime_in_seconds:%d\r\n\r\n",
		int(time.Since(e.started).Seconds()))
	fmt.Fprintf(&b, "# Clients\r\nconnected_clients:%d\r\n\r\n", e.clients.Load())
	fmt.Fprintf(&b, "# Stats\r\ntotal_commands_processed:%d\r\n\r\n", e.processed)
	fmt.Fprintf(&b, "# Persistence\r\naof_enabled:%d\r\n\r\n", aofEnabled)
	fmt.Fprintf(&b, "# Keyspace\r\nkeys:%d\r\n", e.store.Len())
	return resp.BulkString(b.String()), nil
}
