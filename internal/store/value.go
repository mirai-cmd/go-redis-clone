package store

// Value is anything that can live under a key. Each data type reports its
// Redis type name, which TYPE returns and which drives WRONGTYPE checks.
type Value interface {
	Type() string
}

// String is a Redis string.
type String string

// List is a Redis list. It is stored as a pointer so commands can modify it in place.
type List struct {
	items []string
}

func (String) Type() string { return "string" }
func (*List) Type() string  { return "list" }

func (l *List) Len() int { return len(l.items) }

// PushLeft inserts each value at the head, so LPUSH a b c gives [c b a].
func (l *List) PushLeft(values ...string) {
	for _, v := range values {
		l.items = append([]string{v}, l.items...)
	}
}

func (l *List) PushRight(values ...string) {
	l.items = append(l.items, values...)
}

// PopLeft removes and returns the head of the list.
func (l *List) PopLeft() (string, bool) {
	if len(l.items) == 0 {
		return "", false
	}
	v := l.items[0]
	l.items = l.items[1:]
	return v, true
}

// Range returns items from start to stop inclusive. Negative indexes count
// from the end (-1 is the last item), as in LRANGE.
func (l *List) Range(start, stop int) []string {
	n := len(l.items)
	if start < 0 {
		start = max(n+start, 0)
	}
	if stop < 0 {
		stop = n + stop
	}
	stop = min(stop, n-1)
	if start > stop {
		return []string{}
	}
	return l.items[start : stop+1]
}
