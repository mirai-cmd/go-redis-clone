package command

import (
	"strconv"
	"time"

	"github.com/mirai-cmd/go-redis-clone/internal/resp"
	"github.com/mirai-cmd/go-redis-clone/internal/store"
)

func lpush(e *Engine, c *Call) (resp.Value, error) { return push(e, c, (*store.List).PushLeft) }
func rpush(e *Engine, c *Call) (resp.Value, error) { return push(e, c, (*store.List).PushRight) }

// push is shared by LPUSH and RPUSH; the method expression decides which end.
func push(e *Engine, c *Call, pushFn func(*store.List, ...string)) (resp.Value, error) {
	key := c.Args[1]
	list, ok, err := store.GetAs[*store.List](e.store, key)
	if err != nil {
		return resp.Value{}, err
	}
	if !ok {
		list = &store.List{}
		if err := e.store.Set(key, list, time.Time{}); err != nil {
			return resp.Value{}, err
		}
	}
	pushFn(list, c.Args[2:]...)
	return resp.Integer(list.Len()), nil
}

func lpop(e *Engine, c *Call) (resp.Value, error) {
	key := c.Args[1]
	list, ok, err := store.GetAs[*store.List](e.store, key)
	if err != nil {
		return resp.Value{}, err
	}
	if !ok {
		c.Log = nil
		return resp.Null(), nil
	}
	v, _ := list.PopLeft()
	if list.Len() == 0 {
		e.store.Delete(key) // Redis never keeps empty lists
	}
	return resp.BulkString(v), nil
}

func lrange(e *Engine, c *Call) (resp.Value, error) {
	start, err1 := strconv.Atoi(c.Args[2])
	stop, err2 := strconv.Atoi(c.Args[3])
	if err1 != nil || err2 != nil {
		return resp.Value{}, ErrNotInteger
	}
	list, ok, err := store.GetAs[*store.List](e.store, c.Args[1])
	if err != nil {
		return resp.Value{}, err
	}
	if !ok {
		return resp.Array(), nil
	}
	return resp.StringArray(list.Range(start, stop)...), nil
}

func llen(e *Engine, c *Call) (resp.Value, error) {
	list, ok, err := store.GetAs[*store.List](e.store, c.Args[1])
	if err != nil || !ok {
		return resp.Integer(0), err
	}
	return resp.Integer(list.Len()), nil
}
