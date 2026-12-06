package resp

import (
	"fmt"
	"io"
)

// Kind is the RESP type of a reply.
type Kind int

const (
	KindSimpleString Kind = iota
	KindError
	KindInteger
	KindBulkString
	KindNull
	KindArray
)

// Value is one RESP reply. Arrays may contain any kind of Value.
type Value struct {
	Kind  Kind
	Str   string // simple string, error message or bulk string
	Int   int
	Array []Value
}

func SimpleString(s string) Value { return Value{Kind: KindSimpleString, Str: s} }

// Error builds an error reply. msg must include the error code, e.g. "ERR ..."
// or "WRONGTYPE ...".
func Error(msg string) Value     { return Value{Kind: KindError, Str: msg} }
func Integer(n int) Value        { return Value{Kind: KindInteger, Int: n} }
func BulkString(s string) Value  { return Value{Kind: KindBulkString, Str: s} }
func Null() Value                { return Value{Kind: KindNull} }
func Array(items ...Value) Value { return Value{Kind: KindArray, Array: items} }
func OK() Value                  { return SimpleString("OK") }
func (v Value) IsError() bool    { return v.Kind == KindError }

// StringArray builds an array of bulk strings.
func StringArray(items ...string) Value {
	vs := make([]Value, len(items))
	for i, s := range items {
		vs[i] = BulkString(s)
	}
	return Array(vs...)
}

// Write encodes v in RESP format.
func Write(w io.Writer, v Value) error {
	var err error
	switch v.Kind {
	case KindSimpleString:
		_, err = fmt.Fprintf(w, "+%s\r\n", v.Str)
	case KindError:
		_, err = fmt.Fprintf(w, "-%s\r\n", v.Str)
	case KindInteger:
		_, err = fmt.Fprintf(w, ":%d\r\n", v.Int)
	case KindBulkString:
		_, err = fmt.Fprintf(w, "$%d\r\n%s\r\n", len(v.Str), v.Str)
	case KindNull:
		_, err = io.WriteString(w, "$-1\r\n")
	case KindArray:
		if _, err = fmt.Fprintf(w, "*%d\r\n", len(v.Array)); err != nil {
			return err
		}
		for _, item := range v.Array {
			if err = Write(w, item); err != nil {
				return err
			}
		}
	default:
		err = fmt.Errorf("unknown RESP kind %d", v.Kind)
	}
	return err
}

// WriteArray writes a command (an array of bulk strings). The AOF uses it.
func WriteArray(w io.Writer, values []string) error {
	return Write(w, StringArray(values...))
}
