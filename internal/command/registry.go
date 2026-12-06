package command

import (
	"strings"

	"github.com/mirai-cmd/go-redis-clone/internal/resp"
)

// Call is one command invocation handed to a Handler.
type Call struct {
	Args []string

	// Log is what gets appended to the AOF if the handler succeeds. The engine
	// sets it to Args for write commands. A handler may rewrite it (EXPIRE is
	// logged as PEXPIREAT so replay is exact) or set it to nil when the command
	// changed nothing (SET ... NX on an existing key).
	Log []string
}

// Handler runs a command. Functions are values in Go, so the registry can
// store them in a map just like strings or ints.
type Handler func(e *Engine, c *Call) (resp.Value, error)

// CommandSpec describes a command.
type CommandSpec struct {
	// Arity follows the Redis convention and counts the command name:
	// N > 0 means exactly N arguments; N < 0 means at least -N.
	Arity   int
	IsWrite bool // write commands are appended to the AOF
	Handler Handler
}

// commands is the dispatch table. Adding a command means adding one line here.
var commands = map[string]CommandSpec{
	// connection / server
	"PING":   {Arity: -1, Handler: ping},
	"ECHO":   {Arity: 2, Handler: echo},
	"DBSIZE": {Arity: 1, Handler: dbsize},
	"INFO":   {Arity: -1, Handler: info},

	// keyspace
	"DEL":       {Arity: -2, IsWrite: true, Handler: del},
	"EXISTS":    {Arity: -2, Handler: exists},
	"EXPIRE":    {Arity: 3, IsWrite: true, Handler: expire},
	"PEXPIREAT": {Arity: 3, IsWrite: true, Handler: pexpireat},
	"TTL":       {Arity: 2, Handler: ttl},
	"KEYS":      {Arity: 2, Handler: keys},
	"TYPE":      {Arity: 2, Handler: typeCmd},

	// strings
	"SET":  {Arity: -3, IsWrite: true, Handler: set},
	"GET":  {Arity: 2, Handler: get},
	"MSET": {Arity: -3, IsWrite: true, Handler: mset},
	"MGET": {Arity: -2, Handler: mget},
	"INCR": {Arity: 2, IsWrite: true, Handler: incr},
	"DECR": {Arity: 2, IsWrite: true, Handler: decr},

	// lists
	"LPUSH":  {Arity: -3, IsWrite: true, Handler: lpush},
	"RPUSH":  {Arity: -3, IsWrite: true, Handler: rpush},
	"LPOP":   {Arity: 2, IsWrite: true, Handler: lpop},
	"LRANGE": {Arity: 4, Handler: lrange},
	"LLEN":   {Arity: 2, Handler: llen},
}

// lookup finds the spec for args[0] and validates the argument count.
func lookup(args []string) (CommandSpec, error) {
	if len(args) == 0 {
		return CommandSpec{}, &UnknownCommandError{Command: ""}
	}
	name := strings.ToUpper(args[0])
	spec, ok := commands[name]
	if !ok {
		return CommandSpec{}, &UnknownCommandError{Command: args[0]}
	}
	if (spec.Arity > 0 && len(args) != spec.Arity) || (spec.Arity < 0 && len(args) < -spec.Arity) {
		return CommandSpec{}, &ArityError{Command: strings.ToLower(name)}
	}
	return spec, nil
}
