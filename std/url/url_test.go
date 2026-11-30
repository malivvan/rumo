package url_test

import (
	"testing"

	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/require"
)

func TestURLEscapes(t *testing.T) {
	call := func(name, arg string) string {
		return require.Module(t, "url").Call(name, arg).O.(*vm.String).Value
	}

	if got := call("query_escape", "a b&c"); got != "a+b%26c" {
		t.Fatalf("query_escape = %q", got)
	}
	if got := call("query_unescape", "a+b%26c"); got != "a b&c" {
		t.Fatalf("query_unescape = %q", got)
	}
	if got := call("path_escape", "a b/c"); got != "a%20b%2Fc" {
		t.Fatalf("path_escape = %q", got)
	}
	if got := call("path_unescape", "a%20b%2Fc"); got != "a b/c" {
		t.Fatalf("path_unescape = %q", got)
	}
}

func TestURLErrors(t *testing.T) {
	require.Module(t, "url").Call("query_escape").ExpectError()
	require.Module(t, "url").Call("query_escape", vm.UndefinedValue).ExpectError()
	require.Module(t, "url").Call("query_unescape", "%zz").ExpectError()
	require.Module(t, "url").Call("path_unescape", "%zz").ExpectError()
}
