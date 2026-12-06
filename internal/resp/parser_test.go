package resp

import (
	"slices"
	"strings"
	"testing"
)

func TestReadSimpleString(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{
			name:  "valid OK",
			input: "+OK\r\n",
			want:  "OK",
		},
		{
			name:  "valid PONG",
			input: "+PONG\r\n",
			want:  "PONG",
		},
		{
			name:  "empty simple string",
			input: "+\r\n",
			want:  "",
		},
		{
			name:    "invalid prefix",
			input:   "-ERR\r\n",
			wantErr: true,
		},
		{
			name:    "invalid line ending",
			input:   "+HELLO\n",
			wantErr: true,
		},
		{
			name:    "embedded carriage return",
			input:   "+Hello\rWorld\r\n",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			parser := NewParser(strings.NewReader(tt.input))

			got, err := parser.ReadSimpleString()

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error, got nil")
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}

		})
	}
}

func TestReadBulkString(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{
			name:  "normal string",
			input: "$5\r\nhello\r\n",
			want:  "hello",
		},
		{
			name:  "empty string",
			input: "$0\r\n\r\n",
			want:  "",
		},
		{
			name:  "embedded newline",
			input: "$11\r\nhello\nworld\r\n",
			want:  "hello\nworld",
		},
		{
			name:    "invalid length",
			input:   "$abc\r\n",
			wantErr: true,
		},
		{
			name:    "negative length",
			input:   "$-2\r\n",
			wantErr: true,
		},
		{
			name:    "invalid terminator",
			input:   "$3\r\nabcXX",
			wantErr: true,
		},
		{
			name:    "incomplete payload",
			input:   "$5\r\nabc",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := NewParser(strings.NewReader(tt.input))

			got, err := p.ReadBulkString()

			if tt.wantErr {
				if err == nil {
					t.Fatal("expected an error")
				}
				return
			}

			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}

			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}
func TestReadArray(t *testing.T) {
	input := "*3\r\n$3\r\nSET\r\n$4\r\nname\r\n$6\r\ngolang\r\n"

	parser := NewParser(strings.NewReader(input))

	got, err := parser.ReadArray()
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	expected := []string{"SET", "name", "golang"}

	if !slices.Equal(got, expected) {
		t.Errorf("got %v, want %v", got, expected)
	}
}
