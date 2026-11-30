package parser

import "testing"

func TestPosCodecRoundTrip(t *testing.T) {
	for _, p := range []Pos{NoPos, Pos(0), Pos(1), Pos(300)} {
		buf := make([]byte, SizePos(p))
		if n := MarshalPos(0, buf, p); n != len(buf) {
			t.Fatalf("MarshalPos(%d) wrote %d, size %d", p, n, len(buf))
		}
		n, got, err := UnmarshalPos(0, buf)
		if err != nil || got != p || n != len(buf) {
			t.Fatalf("UnmarshalPos = %d, %v, %v; want %d, %v", got, n, err, p, len(buf))
		}
		if skipped, err := posCodec.Skip(buf); err != nil || skipped != len(buf) {
			t.Fatalf("PosCodec.Skip = %d, %v; want %d", skipped, err, len(buf))
		}
	}
}

func TestFileCodecRoundTrip(t *testing.T) {
	fs := NewFileSet()
	f := fs.AddFile("main.rumo", -1, 10)

	buf := make([]byte, SizeFile(f))
	if n := MarshalFile(0, buf, f); n != len(buf) {
		t.Fatalf("MarshalFile wrote %d, size %d", n, len(buf))
	}
	n, got, err := UnmarshalFile(0, buf)
	if err != nil || n != len(buf) {
		t.Fatalf("UnmarshalFile = %d, %v", n, err)
	}
	if got == nil || got.Name != "main.rumo" || got.Size != 10 {
		t.Fatalf("round-trip file = %+v", got)
	}
	if skipped, err := fileCodec.Skip(buf); err != nil || skipped != len(buf) {
		t.Fatalf("fileSerializer.Skip = %d, %v", skipped, err)
	}

	// A nil file keeps its identity through the optional tag.
	nilBuf := make([]byte, fileCodec.Size(nil))
	fileCodec.Marshal(nil, nilBuf)
	decoded, n, err := fileCodec.Unmarshal(nilBuf)
	if err != nil || decoded != nil || n != len(nilBuf) {
		t.Fatalf("nil round-trip = %+v, %d, %v", decoded, n, err)
	}
}

func TestFileSetCodecRoundTrip(t *testing.T) {
	fs := NewFileSet()
	fs.AddFile("a.rumo", -1, 5)
	fs.AddFile("b.rumo", 10, 7)

	buf := make([]byte, SizeFileSet(fs))
	if n := MarshalFileSet(0, buf, fs); n != len(buf) {
		t.Fatalf("MarshalFileSet wrote %d, size %d", n, len(buf))
	}
	n, got, err := UnmarshalFileSet(0, buf)
	if err != nil || n != len(buf) {
		t.Fatalf("UnmarshalFileSet = %d, %v", n, err)
	}
	if got == nil || len(got.Files) != 2 {
		t.Fatalf("round-trip file set = %+v", got)
	}
	if got.Files[0].Name != "a.rumo" || got.Files[1].Name != "b.rumo" {
		t.Fatalf("file names = %q, %q", got.Files[0].Name, got.Files[1].Name)
	}
	if skipped, err := fileSetCodec.Skip(buf); err != nil || skipped != len(buf) {
		t.Fatalf("fileSetSerializer.Skip = %d, %v", skipped, err)
	}

	// Truncated input must be reported, not panicked on.
	if _, _, err := UnmarshalFileSet(0, buf[:len(buf)/2]); err == nil {
		t.Fatal("UnmarshalFileSet accepted truncated input")
	}
	if _, err := fileSetCodec.Skip(buf[:len(buf)/2]); err == nil {
		t.Fatal("fileSetSerializer.Skip accepted truncated input")
	}
}
