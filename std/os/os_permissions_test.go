package os

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/malivvan/rumo/vm"
)

func ctxWith(p vm.Permissions) context.Context {
	return vm.ContextWithPermissions(context.Background(), p)
}

func TestEnvReadPermission(t *testing.T) {
	t.Setenv("RUMO_ENV_READ_TEST", "hello")
	denied := ctxWith(vm.Permissions{})
	if _, err := osGetenv(denied, &vm.String{Value: "RUMO_ENV_READ_TEST"}); err != vm.ErrNotPermitted {
		t.Fatalf("getenv deny: got %v, want ErrNotPermitted", err)
	}
	if _, err := osEnviron(denied); err != vm.ErrNotPermitted {
		t.Fatalf("environ deny: got %v, want ErrNotPermitted", err)
	}
	allowed := ctxWith(vm.Permissions{AllowEnvRead: true})
	got, err := osGetenv(allowed, &vm.String{Value: "RUMO_ENV_READ_TEST"})
	if err != nil {
		t.Fatalf("getenv allow: %v", err)
	}
	if s, ok := got.(*vm.String); !ok || s.Value != "hello" {
		t.Fatalf("getenv allow: got %v", got)
	}
}

func TestFileMetadataPermissions(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(name, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}

	denied := ctxWith(vm.Permissions{})
	if _, err := osStat(denied, &vm.String{Value: name}); err != vm.ErrNotPermitted {
		t.Fatalf("stat deny: got %v", err)
	}
	if _, err := osChmod(denied, &vm.String{Value: name}, &vm.Int{Value: 0o600}); err != vm.ErrNotPermitted {
		t.Fatalf("chmod deny: got %v", err)
	}
	if _, err := osRemove(denied, &vm.String{Value: name}); err != vm.ErrNotPermitted {
		t.Fatalf("remove deny: got %v", err)
	}
	if _, err := os.Stat(name); err != nil {
		t.Fatalf("denied remove mutated the filesystem: %v", err)
	}

	allowedStat := ctxWith(vm.Permissions{AllowFileStat: true})
	if _, err := osStat(allowedStat, &vm.String{Value: name}); err != nil {
		t.Fatalf("stat allow: %v", err)
	}
	allowedWrite := ctxWith(vm.Permissions{AllowFileWrite: true})
	if _, err := osChmod(allowedWrite, &vm.String{Value: name}, &vm.Int{Value: 0o600}); err != nil {
		t.Fatal(err)
	}
}

func TestOpenFileFlagPermissions(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "file.txt")
	if err := os.WriteFile(name, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	open := func(p vm.Permissions, flags int64) (vm.Object, error) {
		return osOpenFile(ctxWith(p), &vm.String{Value: name}, &vm.Int{Value: flags}, &vm.Int{Value: 0o644})
	}
	if _, err := open(vm.Permissions{AllowFileWrite: true}, int64(os.O_RDONLY)); err != vm.ErrNotPermitted {
		t.Fatalf("O_RDONLY with write-only: got %v", err)
	}
	if _, err := open(vm.Permissions{AllowFileRead: true}, int64(os.O_WRONLY)); err != vm.ErrNotPermitted {
		t.Fatalf("O_WRONLY with read-only: got %v", err)
	}
	if _, err := open(vm.Permissions{AllowFileRead: true}, int64(os.O_RDWR)); err != vm.ErrNotPermitted {
		t.Fatalf("O_RDWR with read-only: got %v", err)
	}
	if _, err := open(vm.Permissions{AllowFileWrite: true}, int64(os.O_RDWR)); err != vm.ErrNotPermitted {
		t.Fatalf("O_RDWR with write-only: got %v", err)
	}
	obj, err := open(vm.Permissions{AllowFileRead: true, AllowFileWrite: true}, int64(os.O_RDWR))
	if err != nil {
		t.Fatalf("O_RDWR with both: %v", err)
	}
	closeHandle(t, obj)
}

// closeHandle closes a handle returned by os.open/create/open_file. Tests that
// open files must close them before the temp directory is removed: Windows
// refuses to unlink a file that is still open.
func closeHandle(t *testing.T, obj vm.Object) {
	t.Helper()
	m, ok := obj.(*vm.Map)
	if !ok {
		t.Fatalf("handle is %T, want *vm.Map", obj)
	}
	fn, ok := m.Value["close"].(*vm.BuiltinFunction)
	if !ok {
		t.Fatal("handle has no close method")
	}
	res, err := fn.Call(ctxWith(vm.UnrestrictedPermissions()))
	if err != nil {
		t.Fatalf("close: %v", err)
	}
	if res != vm.TrueValue {
		t.Fatalf("close returned %v, want true", res)
	}
}

func TestFileHandlePermissionBypasses(t *testing.T) {
	dir := t.TempDir()
	name := filepath.Join(dir, "file.txt")
	ctx := ctxWith(vm.Permissions{AllowFileWrite: true})
	obj, err := osCreate(ctx, &vm.String{Value: name})
	if err != nil {
		t.Fatalf("create with write permission: %v", err)
	}
	m, ok := obj.(*vm.Map)
	if !ok {
		t.Fatalf("create returned %T", obj)
	}
	call := func(fn string, ctx context.Context, args ...vm.Object) (vm.Object, error) {
		f, ok := m.Value[fn].(*vm.BuiltinFunction)
		if !ok {
			t.Fatalf("%s is not callable", fn)
		}
		return f.Call(ctx, args...)
	}
	denied := ctxWith(vm.Permissions{})
	if _, err := call("chdir", denied); err != vm.ErrNotPermitted {
		t.Fatalf("file.chdir without AllowChdir: got %v", err)
	}
	if _, err := call("chmod", denied, &vm.Int{Value: 0o600}); err != vm.ErrNotPermitted {
		t.Fatalf("file.chmod without AllowFileWrite: got %v", err)
	}

	t.Cleanup(func() {
		if _, err := call("close", ctxWith(vm.UnrestrictedPermissions())); err != nil {
			t.Errorf("closing file handle: %v", err)
		}
	})
}
