package json

import (
	"bytes"
	"context"
	gojson "encoding/json"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/module"
)

var Module = module.NewBuiltin().
	Func("decode(data bytes|string) (v any)											decodes JSON-encoded data and returns the resulting value", jsonDecode).
	Func("encode(v any) (data bytes)												returns the JSON encoding of v", jsonEncode).
	Func("indent(data bytes|string, prefix string, indent string) (result bytes)	returns an indented form of the JSON-encoded data", jsonIndent).
	Func("html_escape(data bytes|string) (result bytes)								returns the JSON-encoded data with &, <, and > characters escaped to \u0026, \u003c, and \u003e", jsonHTMLEscape)

func checkJSONInput(ctx context.Context, n int) error {
	cfg := vm.ConfigFromContext(ctx)
	if cfg.MaxBytesLen > 0 && n > cfg.MaxBytesLen {
		return vm.ErrBytesLimit
	}
	if cfg.MaxStringLen > 0 && n > cfg.MaxStringLen {
		return vm.ErrStringLimit
	}
	return nil
}

func checkJSONOutput(ctx context.Context, b []byte) error {
	cfg := vm.ConfigFromContext(ctx)
	if cfg.MaxBytesLen > 0 && len(b) > cfg.MaxBytesLen {
		return vm.ErrBytesLimit
	}
	return nil
}

func checkDecodedValue(ctx context.Context, o vm.Object) error {
	cfg := vm.ConfigFromContext(ctx)
	if cfg.MaxAllocs > 0 && vm.CountAllocs(o) > cfg.MaxAllocs {
		return vm.ErrObjectAllocLimit
	}
	switch v := o.(type) {
	case *vm.String:
		if cfg.MaxStringLen > 0 && len(v.Value) > cfg.MaxStringLen {
			return vm.ErrStringLimit
		}
	case *vm.Bytes:
		if cfg.MaxBytesLen > 0 && len(v.Value) > cfg.MaxBytesLen {
			return vm.ErrBytesLimit
		}
	case *vm.Array:
		for _, e := range v.Value {
			if err := checkDecodedValue(ctx, e); err != nil {
				return err
			}
		}
	case *vm.Map:
		for k, e := range v.Value {
			if cfg.MaxStringLen > 0 && len(k) > cfg.MaxStringLen {
				return vm.ErrStringLimit
			}
			if err := checkDecodedValue(ctx, e); err != nil {
				return err
			}
		}
	}
	return nil
}

func jsonDecode(ctx context.Context, args ...vm.Object) (ret vm.Object, err error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}

	switch o := args[0].(type) {
	case *vm.Bytes:
		if err := checkJSONInput(ctx, len(o.Value)); err != nil {
			return nil, err
		}
		v, err := Decode(o.Value)
		if err != nil {
			return &vm.Error{
				Value: &vm.String{Value: err.Error()},
			}, nil
		}
		if err := checkDecodedValue(ctx, v); err != nil {
			return nil, err
		}
		return v, nil
	case *vm.String:
		if err := checkJSONInput(ctx, len(o.Value)); err != nil {
			return nil, err
		}
		v, err := Decode([]byte(o.Value))
		if err != nil {
			return &vm.Error{
				Value: &vm.String{Value: err.Error()},
			}, nil
		}
		if err := checkDecodedValue(ctx, v); err != nil {
			return nil, err
		}
		return v, nil
	default:
		return nil, vm.ErrInvalidArgumentType{
			Name:     "first",
			Expected: "bytes/string",
			Found:    args[0].TypeName(),
		}
	}
}

func jsonEncode(ctx context.Context, args ...vm.Object) (ret vm.Object, err error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}

	b, err := Encode(args[0])
	if err != nil {
		return &vm.Error{Value: &vm.String{Value: err.Error()}}, nil
	}
	if err := checkJSONOutput(ctx, b); err != nil {
		return nil, err
	}

	return &vm.Bytes{Value: b}, nil
}

func jsonIndent(ctx context.Context, args ...vm.Object) (ret vm.Object, err error) {
	if len(args) != 3 {
		return nil, vm.ErrWrongNumArguments
	}

	prefix, ok := vm.ToString(args[1])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{
			Name:     "prefix",
			Expected: "string(compatible)",
			Found:    args[1].TypeName(),
		}
	}

	indent, ok := vm.ToString(args[2])
	if !ok {
		return nil, vm.ErrInvalidArgumentType{
			Name:     "indent",
			Expected: "string(compatible)",
			Found:    args[2].TypeName(),
		}
	}

	switch o := args[0].(type) {
	case *vm.Bytes:
		if err := checkJSONInput(ctx, len(o.Value)); err != nil {
			return nil, err
		}
		var dst bytes.Buffer
		err := gojson.Indent(&dst, o.Value, prefix, indent)
		if err != nil {
			return &vm.Error{
				Value: &vm.String{Value: err.Error()},
			}, nil
		}
		if err := checkJSONOutput(ctx, dst.Bytes()); err != nil {
			return nil, err
		}
		return &vm.Bytes{Value: dst.Bytes()}, nil
	case *vm.String:
		if err := checkJSONInput(ctx, len(o.Value)); err != nil {
			return nil, err
		}
		var dst bytes.Buffer
		err := gojson.Indent(&dst, []byte(o.Value), prefix, indent)
		if err != nil {
			return &vm.Error{
				Value: &vm.String{Value: err.Error()},
			}, nil
		}
		if err := checkJSONOutput(ctx, dst.Bytes()); err != nil {
			return nil, err
		}
		return &vm.Bytes{Value: dst.Bytes()}, nil
	default:
		return nil, vm.ErrInvalidArgumentType{
			Name:     "first",
			Expected: "bytes/string",
			Found:    args[0].TypeName(),
		}
	}
}

func jsonHTMLEscape(ctx context.Context, args ...vm.Object) (ret vm.Object, err error) {
	if len(args) != 1 {
		return nil, vm.ErrWrongNumArguments
	}

	switch o := args[0].(type) {
	case *vm.Bytes:
		if err := checkJSONInput(ctx, len(o.Value)); err != nil {
			return nil, err
		}
		var dst bytes.Buffer
		gojson.HTMLEscape(&dst, o.Value)
		if err := checkJSONOutput(ctx, dst.Bytes()); err != nil {
			return nil, err
		}
		return &vm.Bytes{Value: dst.Bytes()}, nil
	case *vm.String:
		if err := checkJSONInput(ctx, len(o.Value)); err != nil {
			return nil, err
		}
		var dst bytes.Buffer
		gojson.HTMLEscape(&dst, []byte(o.Value))
		if err := checkJSONOutput(ctx, dst.Bytes()); err != nil {
			return nil, err
		}
		return &vm.Bytes{Value: dst.Bytes()}, nil
	default:
		return nil, vm.ErrInvalidArgumentType{
			Name:     "first",
			Expected: "bytes/string",
			Found:    args[0].TypeName(),
		}
	}
}
