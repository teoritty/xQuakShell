package detachwin

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"testing"
)

func TestFrameRoundTrip(t *testing.T) {
	frames := []Frame{
		{Kind: KindCall, ID: 7, Method: "GetFolders", Args: []json.RawMessage{json.RawMessage(`"a"`), json.RawMessage(`3`)}},
		{Kind: KindResult, ID: 7, Result: json.RawMessage(`{"ok":true}`)},
		{Kind: KindResult, ID: 8, Error: "session not found"},
		{Kind: KindEvent, Event: "TerminalOutput", Data: json.RawMessage(`{"sessionId":"s1","output":"aGk="}`)},
		{Kind: KindControl, Method: ControlReturn, Data: json.RawMessage(`{"tabId":"s1"}`)},
	}
	var buf bytes.Buffer
	for _, f := range frames {
		if err := WriteFrame(&buf, f); err != nil {
			t.Fatalf("WriteFrame(%s): %v", f.Kind, err)
		}
	}
	for i, want := range frames {
		got, err := ReadFrame(&buf)
		if err != nil {
			t.Fatalf("ReadFrame #%d: %v", i, err)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("frame #%d = %+v, want %+v; a frame must survive the pipe unchanged", i, got, want)
		}
	}
	if _, err := ReadFrame(&buf); !errors.Is(err, io.EOF) {
		t.Errorf("ReadFrame on an empty stream = %v, want io.EOF; a closed pipe is how the peer says goodbye", err)
	}
}

// countingReader fails the test if the decoder reads past the header of an oversized frame: the
// cap exists so a hostile or broken peer cannot make this process allocate what it announces.
type countingReader struct {
	r    io.Reader
	read int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.read += n
	return n, err
}

func TestReadFrameRejectsOversize(t *testing.T) {
	var buf bytes.Buffer
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], MaxFrameBytes+1)
	buf.Write(hdr[:])
	buf.Write(make([]byte, 64))
	cr := &countingReader{r: &buf}

	_, err := ReadFrame(cr)
	if !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("ReadFrame = %v, want ErrFrameTooLarge", err)
	}
	if cr.read != 4 {
		t.Errorf("read %d bytes, want 4; the body of an oversized frame must not be read", cr.read)
	}
}

func TestWriteFrameRejectsOversize(t *testing.T) {
	big := json.RawMessage(`"` + string(bytes.Repeat([]byte("x"), MaxFrameBytes)) + `"`)
	var buf bytes.Buffer
	if err := WriteFrame(&buf, Frame{Kind: KindEvent, Event: "x", Data: big}); !errors.Is(err, ErrFrameTooLarge) {
		t.Fatalf("WriteFrame = %v, want ErrFrameTooLarge; the writer must not emit what the reader refuses", err)
	}
	if buf.Len() != 0 {
		t.Errorf("wrote %d bytes of a refused frame, want 0", buf.Len())
	}
}

func TestReadFrameTruncated(t *testing.T) {
	var full bytes.Buffer
	if err := WriteFrame(&full, Frame{Kind: KindEvent, Event: "VaultLocked"}); err != nil {
		t.Fatal(err)
	}
	cut := full.Bytes()[:full.Len()-2]
	if _, err := ReadFrame(bytes.NewReader(cut)); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("ReadFrame of a cut frame = %v, want io.ErrUnexpectedEOF", err)
	}
	if _, err := ReadFrame(bytes.NewReader(full.Bytes()[:2])); !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Errorf("ReadFrame of a cut header = %v, want io.ErrUnexpectedEOF", err)
	}
}

func TestReadFrameRejectsMalformedBody(t *testing.T) {
	var buf bytes.Buffer
	var hdr [4]byte
	binary.BigEndian.PutUint32(hdr[:], 3)
	buf.Write(hdr[:])
	buf.WriteString("{{{")
	if _, err := ReadFrame(&buf); !errors.Is(err, ErrMalformedFrame) {
		t.Errorf("ReadFrame = %v, want ErrMalformedFrame", err)
	}
}
