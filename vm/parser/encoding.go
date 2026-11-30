package parser

import (
	"fmt"

	"github.com/malivvan/binco"
	bvalues "github.com/malivvan/binco/pkg/byte/values"
	bvarint "github.com/malivvan/binco/pkg/byte/varint"
)

// PosCodec is the binco serializer for Pos values.
type PosCodec struct{}

// Marshal writes p into bs.
func (PosCodec) Marshal(p Pos, bs []byte) int {
	return bvarint.Int.Marshal(int(p), bs)
}

// Unmarshal reads a Pos from bs.
func (PosCodec) Unmarshal(bs []byte) (p Pos, n int, err error) {
	v, n, err := bvarint.Int.Unmarshal(bs)
	return Pos(v), n, err
}

// Size reports the encoded size of p.
func (PosCodec) Size(p Pos) int {
	return bvarint.Int.Size(int(p))
}

// Skip advances over an encoded Pos.
func (PosCodec) Skip(bs []byte) (int, error) {
	return bvarint.Int.Skip(bs)
}

var (
	posCodec       = PosCodec{}
	fileCodec      = fileSerializer{}
	fileSetCodec   = fileSetSerializer{}
	fileSliceCodec = bvalues.NewSliceSerializer[*SourceFile](fileCodec, nil)
	intSliceCodec  = bvalues.NewSliceSerializer[int](bvarint.Int, nil)
)

// fileSerializer encodes a *SourceFile; a nil file is written as a single
// zero tag so that optional values stay distinguishable from empty ones.
type fileSerializer struct{}

func (fileSerializer) Marshal(f *SourceFile, bs []byte) int {
	if f == nil {
		return bvarint.Uint8.Marshal(0, bs)
	}
	n := bvarint.Uint8.Marshal(1, bs)
	n += bvalues.String.Marshal(f.Name, bs[n:])
	n += bvarint.Int.Marshal(f.Base, bs[n:])
	n += bvarint.Int.Marshal(f.Size, bs[n:])
	n += intSliceCodec.Marshal(f.Lines, bs[n:])
	return n
}

func (fileSerializer) Unmarshal(bs []byte) (*SourceFile, int, error) {
	tag, n, err := bvarint.Uint8.Unmarshal(bs)
	if err != nil {
		return nil, 0, err
	}
	if tag == 0 {
		return nil, n, nil
	}
	if tag != 1 {
		return nil, n, fmt.Errorf("unmarshal: invalid source file tag %d", tag)
	}
	f := &SourceFile{}
	if f.Name, n, err = unmarshalAt(bvalues.String, bs, n); err != nil {
		return nil, n, err
	}
	if f.Base, n, err = unmarshalAt(bvarint.Int, bs, n); err != nil {
		return nil, n, err
	}
	if f.Size, n, err = unmarshalAt(bvarint.Int, bs, n); err != nil {
		return nil, n, err
	}
	if f.Lines, n, err = unmarshalAt(intSliceCodec, bs, n); err != nil {
		return nil, n, err
	}
	return f, n, nil
}

func (fileSerializer) Size(f *SourceFile) int {
	if f == nil {
		return bvarint.Uint8.Size(0)
	}
	return bvarint.Uint8.Size(1) +
		bvalues.String.Size(f.Name) +
		bvarint.Int.Size(f.Base) +
		bvarint.Int.Size(f.Size) +
		intSliceCodec.Size(f.Lines)
}

func (s fileSerializer) Skip(bs []byte) (int, error) {
	_, n, err := s.Unmarshal(bs)
	return n, err
}

// fileSetSerializer encodes a *SourceFileSet.
type fileSetSerializer struct{}

func (fileSetSerializer) Marshal(fs *SourceFileSet, bs []byte) int {
	if fs == nil {
		return bvarint.Uint8.Marshal(0, bs)
	}
	n := bvarint.Uint8.Marshal(1, bs)
	n += bvarint.Int.Marshal(fs.Base, bs[n:])
	n += fileSliceCodec.Marshal(fs.Files, bs[n:])
	return n
}

func (fileSetSerializer) Unmarshal(bs []byte) (*SourceFileSet, int, error) {
	tag, n, err := bvarint.Uint8.Unmarshal(bs)
	if err != nil {
		return nil, 0, err
	}
	if tag == 0 {
		return nil, n, nil
	}
	if tag != 1 {
		return nil, n, fmt.Errorf("unmarshal: invalid source file set tag %d", tag)
	}
	fs := NewFileSet()
	if fs.Base, n, err = unmarshalAt(bvarint.Int, bs, n); err != nil {
		return nil, n, err
	}
	if fs.Files, n, err = unmarshalAt(fileSliceCodec, bs, n); err != nil {
		return nil, n, err
	}
	for i := range fs.Files {
		if fs.Files[i] != nil {
			fs.Files[i].set = fs
		}
	}
	return fs, n, nil
}

func (fileSetSerializer) Size(fs *SourceFileSet) int {
	if fs == nil {
		return bvarint.Uint8.Size(0)
	}
	return bvarint.Uint8.Size(1) +
		bvarint.Int.Size(fs.Base) +
		fileSliceCodec.Size(fs.Files)
}

func (s fileSetSerializer) Skip(bs []byte) (int, error) {
	_, n, err := s.Unmarshal(bs)
	return n, err
}

// unmarshalAt decodes one value from bs[n:] and returns the updated offset.
func unmarshalAt[T any](s binco.Serializer[T], bs []byte, n int) (T, int, error) {
	v, read, err := s.Unmarshal(bs[n:])
	return v, n + read, err
}

// SizeFile returns the size of the encoded SourceFile.
func SizeFile(f *SourceFile) int {
	return fileCodec.Size(f)
}

// MarshalFile encodes the SourceFile into the buffer.
func MarshalFile(n int, b []byte, f *SourceFile) int {
	return n + fileCodec.Marshal(f, b[n:])
}

// UnmarshalFile decodes the SourceFile from the buffer.
func UnmarshalFile(nn int, b []byte) (n int, f *SourceFile, err error) {
	f, n, err = fileCodec.Unmarshal(b[nn:])
	if err != nil {
		return nn, nil, err
	}
	return nn + n, f, nil
}

// SizeFileSet returns the size of the encoded SourceFileSet.
func SizeFileSet(fs *SourceFileSet) int {
	return fileSetCodec.Size(fs)
}

// MarshalFileSet encodes the SourceFileSet into the buffer.
func MarshalFileSet(n int, b []byte, fs *SourceFileSet) int {
	return n + fileSetCodec.Marshal(fs, b[n:])
}

// UnmarshalFileSet decodes the SourceFileSet from the buffer.
func UnmarshalFileSet(nn int, b []byte) (n int, fs *SourceFileSet, err error) {
	fs, n, err = fileSetCodec.Unmarshal(b[nn:])
	if err != nil {
		return nn, nil, err
	}
	return nn + n, fs, nil
}

// SizePos returns the size of the encoded Pos.
func SizePos(p Pos) int {
	return posCodec.Size(p)
}

// MarshalPos encodes the Pos into the buffer.
func MarshalPos(n int, b []byte, p Pos) int {
	return n + posCodec.Marshal(p, b[n:])
}

// UnmarshalPos decodes the Pos from the buffer.
func UnmarshalPos(nn int, b []byte) (n int, p Pos, err error) {
	p, n, err = posCodec.Unmarshal(b[nn:])
	if err != nil {
		return nn, NoPos, err
	}
	return nn + n, p, nil
}
