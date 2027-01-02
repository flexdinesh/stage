package workerchan

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

// pieces serves b at most size bytes a read, then endless filler without a
// line end if endless is set. read counts what was taken.
type pieces struct {
	b       []byte
	size    int
	endless int
	read    int
}

func (p *pieces) Read(out []byte) (int, error) {
	n := min(len(out), p.size)
	if len(p.b) > 0 {
		n = copy(out[:n], p.b)
		p.b = p.b[n:]
	} else {
		n = min(n, p.endless)
		if n == 0 {
			return 0, io.EOF
		}
		copy(out[:n], bytes.Repeat([]byte("x"), n))
		p.endless -= n
	}
	p.read += n
	return n, nil
}

func decodeAny(t *testing.T, raw []byte) any {
	t.Helper()
	var v any
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	if err := d.Decode(&v); err != nil {
		t.Fatalf("body %q: %v", raw, err)
	}
	return v
}

// What WriteEvent writes, the reader and the strict decoder read back,
// whatever surrounds it and however it is split. A message that cannot be
// encoded leaves the stream untouched.
func FuzzEnvelopeRoundTrip(f *testing.F) {
	f.Add("a:1", KindPing, "", int64(0), int64(1_767_225_600), []byte(nil), "", "", uint8(1))
	f.Add("w1", "adapter.launch", "a:1", int64(3), int64(0), []byte(`{"directory":"/home/user/acme/app","prompt":"fix\nthe <b>build</b>"}`), "", "", uint8(7))
	f.Add("a:2", KindResult, "", int64(0), int64(0), []byte("{\n  \"data\": \"\u2028\\r\\n\\n\"\n}"), CodeInternal, "devbox: no\r\n\r\nevent: rpc", uint8(64))
	f.Add("a:3", KindResult, "", int64(0), int64(0), []byte(`{"cut":`), "", "", uint8(1))
	f.Fuzz(func(t *testing.T, id, kind, call string, conn, deadline int64, body []byte, code, message string, size uint8) {
		for _, s := range []string{id, kind, call, code, message} {
			if !utf8.ValidString(s) {
				t.Skip()
			}
		}
		want := Envelope{ID: id, Kind: kind, ConnectionID: conn, Call: call, Body: body}
		if deadline != 0 {
			at := time.Unix(deadline%(1<<36), 0).UTC()
			want.Deadline = &at
		}
		if code != "" || message != "" {
			want.Error = &Error{Code: code, Message: message}
		}
		var b bytes.Buffer
		if err := WriteEvent(&b, EventRPC, want); err != nil {
			if b.Len() > 0 {
				t.Fatalf("a failed write left %q on the stream", b.Bytes())
			}
			if len(body) == 0 || json.Valid(body) {
				t.Fatal(err)
			}
			return
		}
		_ = WriteComment(&b, "keepalive")
		_ = WriteEvent(&b, EventRPC, want)
		rd := NewReader(&pieces{b: b.Bytes(), size: int(size) + 1})
		for range 2 {
			ev, err := rd.Next()
			if err != nil || ev.Name != EventRPC {
				t.Fatalf("event %+v: %v", ev, err)
			}
			var got Envelope
			d := json.NewDecoder(bytes.NewReader(ev.Data))
			d.DisallowUnknownFields()
			if err := d.Decode(&got); err != nil {
				t.Fatalf("%s: %v", ev.Data, err)
			}
			if len(body) > 0 && !reflect.DeepEqual(decodeAny(t, got.Body), decodeAny(t, body)) || len(body) == 0 && got.Body != nil {
				t.Fatalf("body %q, want %q", got.Body, body)
			}
			sent := want
			got.Body, sent.Body = nil, nil
			if !reflect.DeepEqual(got, sent) {
				t.Fatalf("read %+v, want %+v", got, sent)
			}
		}
		if _, err := rd.Next(); !errors.Is(err, io.EOF) {
			t.Fatalf("after the last event: %v", err)
		}
	})
}

// readBuffer is what NewReader reads ahead.
const readBuffer = 64 << 10

// Events do not depend on how the stream is split, and the reader gives up
// on an event past its limit, a line that never ends included.
func FuzzReader(f *testing.F) {
	const limit = 64
	f.Add([]byte("event: hello\ndata: {\"session\":\"s1\"}\n\n: keepalive\n\nevent: rpc\ndata: {\"kind\":\ndata: \"cancel\"}\n\n"), uint8(0))
	f.Add([]byte("event: rpc\r\ndata: {}\r\n\r\ndata: {\"kind\":\"ping\""), uint8(3))
	f.Add([]byte(strings.Repeat("data: 0123456789\n", 9)), uint8(9))
	f.Fuzz(func(t *testing.T, stream []byte, size uint8) {
		read := func(src *pieces) (out []Event, lines int, err error) {
			rd := NewReader(src)
			rd.max = limit
			rd.OnLine = func() { lines++ }
			for {
				ev, err := rd.Next()
				if err != nil {
					return out, lines, err
				}
				if len(ev.Data) > limit {
					t.Fatalf("an event of %d bytes passed a limit of %d", len(ev.Data), limit)
				}
				out = append(out, ev)
			}
		}
		whole, lines, end := read(&pieces{b: stream, size: len(stream) + 1})
		split, splitLines, splitEnd := read(&pieces{b: stream, size: int(size) + 1})
		if !reflect.DeepEqual(whole, split) || lines != splitLines || end.Error() != splitEnd.Error() {
			t.Fatalf("whole: %q, %d lines, %v\nsplit: %q, %d lines, %v", whole, lines, end, split, splitLines, splitEnd)
		}
		src := &pieces{b: stream, size: 16, endless: 1 << 20}
		if _, _, err := read(src); err == nil || src.read > len(stream)+readBuffer {
			t.Fatalf("read %d bytes of a line that never ends (%v)", src.read-len(stream), err)
		}
	})
}
