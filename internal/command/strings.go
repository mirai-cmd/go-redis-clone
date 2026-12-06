package command

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/mirai-cmd/go-redis-clone/internal/resp"
	"github.com/mirai-cmd/go-redis-clone/internal/store"
)

var errInvalidExpire = errors.New("invalid expire time in 'set' command")

// set implements SET key value [NX|XX] [EX seconds|PX millis|PXAT unix-millis].
func set(e *Engine, c *Call) (resp.Value, error) {
	key, value := c.Args[1], c.Args[2]
	var (
		nx, xx    bool
		expiresAt time.Time
	)

	opts := c.Args[3:]
	for i := 0; i < len(opts); i++ {
		switch opt := strings.ToUpper(opts[i]); opt {
		case "NX":
			nx = true
		case "XX":
			xx = true
		case "EX", "PX", "PXAT":
			if i+1 >= len(opts) || !expiresAt.IsZero() {
				return resp.Value{}, ErrSyntax
			}
			i++
			n, err := strconv.ParseInt(opts[i], 10, 64)
			if err != nil {
				return resp.Value{}, ErrNotInteger
			}
			if n <= 0 {
				return resp.Value{}, errInvalidExpire
			}
			switch opt {
			case "EX":
				expiresAt = time.Now().Add(time.Duration(n) * time.Second)
			case "PX":
				expiresAt = time.Now().Add(time.Duration(n) * time.Millisecond)
			case "PXAT":
				expiresAt = time.UnixMilli(n)
			}
		default:
			return resp.Value{}, ErrSyntax
		}
	}
	if nx && xx {
		return resp.Value{}, ErrSyntax
	}

	exists := e.store.Exists(key)
	if (nx && exists) || (xx && !exists) {
		c.Log = nil // nothing changed, nothing to persist
		return resp.Null(), nil
	}
	if err := e.store.Set(key, store.String(value), expiresAt); err != nil {
		return resp.Value{}, err
	}

	// Log the effect, not the request: NX/XX already succeeded, and a
	// relative EX becomes an absolute PXAT so replay restores the same TTL.
	c.Log = []string{"SET", key, value}
	if !expiresAt.IsZero() {
		c.Log = append(c.Log, "PXAT", strconv.FormatInt(expiresAt.UnixMilli(), 10))
	}
	return resp.OK(), nil
}

func get(e *Engine, c *Call) (resp.Value, error) {
	v, ok, err := stringValue(e, c.Args[1])
	if err != nil {
		return resp.Value{}, err
	}
	if !ok {
		return resp.Null(), nil
	}
	return resp.BulkString(v), nil
}

func mset(e *Engine, c *Call) (resp.Value, error) {
	pairs := c.Args[1:]
	if len(pairs)%2 != 0 {
		return resp.Value{}, &ArityError{Command: "mset"}
	}
	for i := 0; i < len(pairs); i += 2 {
		if err := e.store.Set(pairs[i], store.String(pairs[i+1]), time.Time{}); err != nil {
			return resp.Value{}, err
		}
	}
	return resp.OK(), nil
}

func mget(e *Engine, c *Call) (resp.Value, error) {
	values := make([]resp.Value, 0, len(c.Args)-1)
	for _, key := range c.Args[1:] {
		// Missing keys and keys of another type are both nil in MGET.
		if v, ok, err := stringValue(e, key); ok && err == nil {
			values = append(values, resp.BulkString(v))
		} else {
			values = append(values, resp.Null())
		}
	}
	return resp.Array(values...), nil
}

func incr(e *Engine, c *Call) (resp.Value, error) { return incrBy(e, c.Args[1], 1) }
func decr(e *Engine, c *Call) (resp.Value, error) { return incrBy(e, c.Args[1], -1) }

// incrBy is a read-modify-write. It is only atomic because the Engine runs one
// command at a time; the store's own lock would not stop two INCRs from
// reading the same old value.
func incrBy(e *Engine, key string, delta int) (resp.Value, error) {
	current, ok, err := stringValue(e, key)
	if err != nil {
		return resp.Value{}, err
	}
	n := 0
	if ok {
		if n, err = strconv.Atoi(current); err != nil {
			return resp.Value{}, ErrNotInteger
		}
	}
	n += delta
	if err := e.store.Update(key, store.String(strconv.Itoa(n))); err != nil {
		return resp.Value{}, err
	}
	return resp.Integer(n), nil
}
