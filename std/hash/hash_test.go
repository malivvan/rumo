package hash

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"testing"

	"github.com/malivvan/rumo/vm"
)

func callDigest(t *testing.T, args ...vm.Object) *vm.Bytes {
	t.Helper()
	obj, err := digest(context.Background(), args, sha256.New)
	if err != nil {
		t.Fatalf("digest: %v", err)
	}
	b, ok := obj.(*vm.Bytes)
	if !ok {
		t.Fatalf("digest returned %T, want *vm.Bytes", obj)
	}
	return b
}

func TestDigestKnownVectors(t *testing.T) {
	// SHA-256/SHA-1 vectors are from FIPS 180-4; MD5 is RFC 1321.
	sha256OfAbc := callDigest(t, &vm.String{Value: "abc"})
	if got := hex.EncodeToString(sha256OfAbc.Value); got != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Fatalf("sha256(abc) = %s", got)
	}

	sha1OfAbc, err := digest(context.Background(), []vm.Object{&vm.String{Value: "abc"}}, sha1.New)
	if err != nil {
		t.Fatalf("sha1: %v", err)
	}
	if got := hex.EncodeToString(sha1OfAbc.(*vm.Bytes).Value); got != "a9993e364706816aba3e25717850c26c9cd0d89d" {
		t.Fatalf("sha1(abc) = %s", got)
	}

	md5OfAbc, err := digest(context.Background(), []vm.Object{&vm.Bytes{Value: []byte("abc")}}, md5.New)
	if err != nil {
		t.Fatalf("md5: %v", err)
	}
	if got := hex.EncodeToString(md5OfAbc.(*vm.Bytes).Value); got != "900150983cd24fb0d6963f7d28e17f72" {
		t.Fatalf("md5(abc) = %s", got)
	}
}

func TestDigestArgumentValidation(t *testing.T) {
	if _, err := digest(context.Background(), nil, sha256.New); err != vm.ErrWrongNumArguments {
		t.Fatalf("no args: err = %v, want ErrWrongNumArguments", err)
	}
	if _, err := digest(context.Background(), []vm.Object{&vm.Int{Value: 1}}, sha256.New); err == nil {
		t.Fatal("int argument: expected an error")
	}
}

func TestHmacSHA256KnownVector(t *testing.T) {
	obj, err := hmacSHA256(context.Background(),
		&vm.String{Value: "key"},
		&vm.String{Value: "The quick brown fox jumps over the lazy dog"})
	if err != nil {
		t.Fatalf("hmac_sha256: %v", err)
	}
	got := hex.EncodeToString(obj.(*vm.Bytes).Value)
	want := "f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8"
	if got != want {
		t.Fatalf("hmac_sha256 = %s, want %s", got, want)
	}

	// The module must agree with crypto/hmac for byte inputs too.
	m := hmac.New(sha256.New, []byte("k"))
	m.Write([]byte("data"))
	byObj, err := hmacSHA256(context.Background(), &vm.Bytes{Value: []byte("k")}, &vm.Bytes{Value: []byte("data")})
	if err != nil {
		t.Fatalf("hmac_sha256 bytes: %v", err)
	}
	if hex.EncodeToString(byObj.(*vm.Bytes).Value) != hex.EncodeToString(m.Sum(nil)) {
		t.Fatal("hmac_sha256(bytes) disagrees with crypto/hmac")
	}
}

func TestHmacSHA256ArgumentValidation(t *testing.T) {
	ctx := context.Background()
	if _, err := hmacSHA256(ctx, &vm.String{Value: "k"}); err != vm.ErrWrongNumArguments {
		t.Fatalf("one arg: err = %v, want ErrWrongNumArguments", err)
	}
	if _, err := hmacSHA256(ctx, &vm.Int{Value: 1}, &vm.String{Value: "d"}); err == nil {
		t.Fatal("bad key type: expected an error")
	}
	if _, err := hmacSHA256(ctx, &vm.String{Value: "k"}, &vm.Int{Value: 1}); err == nil {
		t.Fatal("bad data type: expected an error")
	}
}

func TestBytesArg(t *testing.T) {
	if b, ok := bytesArg(&vm.String{Value: "ab"}); !ok || string(b) != "ab" {
		t.Fatalf("bytesArg(string) = %q, %v", b, ok)
	}
	if b, ok := bytesArg(&vm.Bytes{Value: []byte("cd")}); !ok || string(b) != "cd" {
		t.Fatalf("bytesArg(bytes) = %q, %v", b, ok)
	}
	if _, ok := bytesArg(&vm.Int{Value: 1}); ok {
		t.Fatal("bytesArg(int) reported success")
	}
}
