// Package hash exposes cryptographic digest and HMAC helpers.
package hash

import (
	"context"
	"crypto/hmac"
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"hash"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/module"
)

var Module = module.NewBuiltin().
	Func("sha256(data bytes|string) (result bytes)       SHA-256 digest", func(ctx context.Context, args ...vm.Object) (vm.Object, error) { return digest(ctx, args, sha256.New) }).
	Func("sha1(data bytes|string) (result bytes)         SHA-1 digest", func(ctx context.Context, args ...vm.Object) (vm.Object, error) { return digest(ctx, args, sha1.New) }).
	Func("md5(data bytes|string) (result bytes)          MD5 digest", func(ctx context.Context, args ...vm.Object) (vm.Object, error) { return digest(ctx, args, md5.New) }).
	Func("hmac_sha256(key bytes|string, data bytes|string) (result bytes) HMAC-SHA-256", hmacSHA256)

func bytesArg(o vm.Object) ([]byte, bool) {
	switch v := o.(type) {
	case *vm.Bytes:
		return v.Value, true
	case *vm.String:
		return []byte(v.Value), true
	}
	return nil, false
}

func digest(ctx context.Context, args []vm.Object, newHash func() hash.Hash) (vm.Object, error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}
	b, ok := bytesArg(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "bytes/string", Found: args[0].TypeName()}
	}
	h := newHash()
	_, _ = h.Write(b)
	return &vm.Bytes{Value: h.Sum(nil)}, nil
}

func hmacSHA256(ctx context.Context, args ...vm.Object) (vm.Object, error) {
	if len(args) != 2 {
		return nil, vm.ErrWrongNumArguments
	}
	key, ok := bytesArg(args[0])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "first", Expected: "bytes/string", Found: args[0].TypeName()}
	}
	data, ok := bytesArg(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{Name: "second", Expected: "bytes/string", Found: args[1].TypeName()}
	}
	m := hmac.New(sha256.New, key)
	_, _ = m.Write(data)
	return &vm.Bytes{Value: m.Sum(nil)}, nil
}
