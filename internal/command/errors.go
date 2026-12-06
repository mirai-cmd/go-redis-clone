package command

import (
	"errors"
	"fmt"

	"github.com/mirai-cmd/go-redis-clone/internal/resp"
	"github.com/mirai-cmd/go-redis-clone/internal/store"
)

var (
	ErrSyntax     = errors.New("syntax error")
	ErrNotInteger = errors.New("value is not an integer or out of range")
)

// ArityError means a command got the wrong number of arguments.
type ArityError struct{ Command string }

func (e *ArityError) Error() string {
	return fmt.Sprintf("wrong number of arguments for '%s' command", e.Command)
}

// UnknownCommandError means no command with that name is registered.
type UnknownCommandError struct{ Command string }

func (e *UnknownCommandError) Error() string {
	return fmt.Sprintf("unknown command '%s'", e.Command)
}

// ErrorReply converts an error to a Redis error reply. Redis prefixes every
// error with a code: WRONGTYPE for type mismatches, ERR for everything else.
func ErrorReply(err error) resp.Value {
	if errors.Is(err, store.ErrWrongType) {
		return resp.Error("WRONGTYPE " + err.Error())
	}
	return resp.Error("ERR " + err.Error())
}
