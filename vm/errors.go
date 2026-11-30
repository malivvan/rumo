package vm

import (
	"errors"
	"fmt"
)

var (
	// ErrStackOverflow is a stack overflow error.
	ErrStackOverflow = errors.New("stack overflow")

	// ErrObjectAllocLimit is an objects allocation limit error.
	ErrObjectAllocLimit = errors.New("object allocation limit exceeded")

	// ErrIndexOutOfBounds is an error where a given index is out of the
	// bounds.
	ErrIndexOutOfBounds = errors.New("index out of bounds")

	// ErrInvalidIndexType represents an invalid index type.
	ErrInvalidIndexType = errors.New("invalid index type")

	// ErrInvalidIndexValueType represents an invalid index value type.
	ErrInvalidIndexValueType = errors.New("invalid index value type")

	// ErrInvalidIndexOnError represents an invalid index on error.
	ErrInvalidIndexOnError = errors.New("invalid index on error")

	// ErrInvalidOperator represents an error for invalid operator usage.
	ErrInvalidOperator = errors.New("invalid operator")

	// ErrWrongNumArguments represents a wrong number of arguments error.
	ErrWrongNumArguments = errors.New("wrong number of arguments")

	// ErrBytesLimit represents an error where the size of bytes value exceeds
	// the limit.
	ErrBytesLimit = errors.New("exceeding bytes size limit")

	// ErrStringLimit represents an error where the size of string value
	// exceeds the limit.
	ErrStringLimit = errors.New("exceeding string size limit")

	// ErrNotIndexable is an error where an Object is not indexable.
	ErrNotIndexable = errors.New("not indexable")

	// ErrNotIndexAssignable is an error where an Object is not index
	// assignable.
	ErrNotIndexAssignable = errors.New("not index-assignable")

	// ErrNotImplemented is an error where an Object has not implemented a
	// required method.
	ErrNotImplemented = errors.New("not implemented")

	// ErrInvalidRangeStep is an error where the step parameter is less than or equal to 0 when using builtin range function.
	ErrInvalidRangeStep = errors.New("range step must be greater than 0")

	// ErrVMAborted is an error to denote the VM was forcibly terminated without proper exit.
	ErrVMAborted = errors.New("virtual machine aborted")

	// ErrChannelAlreadyClosed is returned when close() is called on an already-closed channel.
	ErrChannelAlreadyClosed = errors.New("channel already closed")

	// ErrSendOnClosedChannel is returned when send() is called on a closed channel.
	ErrSendOnClosedChannel = errors.New("send on closed channel")

	// ErrDivisionByZero is returned when an integer division or modulo
	// operation has a zero right-hand operand.
	ErrDivisionByZero = errors.New("division by zero")

	// ErrNotPermitted is returned when a script attempts an operation that has
	// been denied by the VM's Permissions configuration.
	ErrNotPermitted = errors.New("operation not permitted")

	// ErrFormatWidthLimit is returned when a width or precision specifier in a
	// format string exceeds Config.MaxFormatWidth.  This prevents a DoS where a
	// tiny format string such as "%999999d" would allocate ~1 MB of padding.
	ErrFormatWidthLimit = errors.New("format width/precision exceeds limit")

	// ErrModifyFrozen is returned when a script attempts to mutate (e.g.
	// IndexSet, append-in-place, delete) a value that has been frozen via the
	// `freeze` builtin or constructed as a frozen module export.
	ErrModifyFrozen = errors.New("cannot modify frozen object")

	// ErrNoVM is returned when a builtin that requires a running VM (e.g.
	// routine.start / routine.stop) is invoked from a context without one.
	ErrNoVM = errors.New("no VM in context")

	// ErrTruncatedBytecode is returned when the instruction stream ends in
	// the middle of an instruction (hand-crafted or corrupted bytecode)
	// instead of panicking with an out-of-range index.
	ErrTruncatedBytecode = errors.New("truncated bytecode: instruction stream ends mid-instruction")

	// ErrInvalidInstruction is returned when an instruction cannot be encoded
	// because its opcode or operands are invalid.
	ErrInvalidInstruction = errors.New("invalid instruction")

	// ErrInvalidBytecode is returned when a decoded bytecode program fails
	// verification.
	ErrInvalidBytecode = errors.New("invalid bytecode")

	// ErrTooManyRoutines is returned when spawning a routine would exceed the
	// configured MaxRoutines limit.
	ErrTooManyRoutines = errors.New("too many routines")
)

// ErrInvalidArgumentType represents an invalid argument value type error.
type ErrInvalidArgumentType struct {
	Name     string
	Expected string
	Found    string
}

func (e ErrInvalidArgumentType) Error() string {
	return fmt.Sprintf("invalid type for argument '%s': expected %s, found %s",
		e.Name, e.Expected, e.Found)
}
