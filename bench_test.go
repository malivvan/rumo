package rumo_test

import (
	"testing"

	"github.com/malivvan/rumo"
)

// These benchmarks exist so rumo's numbers can be read next to the ones the
// other Go-embeddable interpreters publish — tengo, goja, otto — instead of
// only against rumo's own history. Each benchmark is therefore the standard
// workload of that comparison, sized the same way it is measured elsewhere:
//
//	BenchmarkFib          recursive fib(35): call overhead and arithmetic
//	BenchmarkFibT         tail-recursive fibt(35), the accumulator form the
//	                      same suites publish next to fib
//	BenchmarkLoop         one million loop iterations
//	BenchmarkClosure      a closure capturing a free variable, called 1000×
//	BenchmarkArrayAccess  1000 passes over a nine-element array
//	BenchmarkRoutine      ten routine starts, each joined with result()
//	BenchmarkChannel      a hundred unbuffered channel round trips
//	BenchmarkCompile      parse + compile of the fib script
//	BenchmarkCloneRun     compile once, then clone + run per iteration
//
// Every benchmark drives the public embedding API — rumo.NewScript, Compile,
// Clone, Run — so what is measured is what an embedder actually does, and the
// compile-once/instantiate-per-run split rumo recommends is visible as its own
// number rather than folded into the others.
const (
	benchFibSrc = `out := 0
fib := func(x) {
	if x < 2 { return x }
	return fib(x-1) + fib(x-2)
}
out = fib(35)
`

	// fibt is the same problem in tail-recursive form: an accumulator pair
	// carried through the recursion, so the interpreter's call path is measured
	// without the exponential re-entry fib has.
	benchFibTSrc = `out := 0
fibt := func(n, a, b) {
	if n == 0 { return a }
	return fibt(n-1, b, a+b)
}
out = fibt(35, 0, 1)
`

	benchLoopSrc = `out := 0
for i := 0; i < 1000000; i++ {
	out += i
}
`

	benchClosureSrc = `out := 0
new_acc := func() {
	total := 0
	return func(n) { total += n; return total }
}
acc := new_acc()
for i := 0; i < 1000; i++ { acc(i) }
out = acc(0)
`

	benchArraySrc = `out := 0
a := [1, 2, 3, 4, 5, 6, 7, 8, 9]
for i := 0; i < 1000; i++ {
	out += a[0] + a[1] + a[2] + a[3] + a[4] + a[5] + a[6] + a[7] + a[8]
}
`

	benchRoutineSrc = `out := 0
for i := 0; i < 10; i++ {
	r := go func(n) { return n * 2 }(i)
	out += r.result()
}
`

	benchChannelSrc = `out := 0
c := chan(0)
for i := 0; i < 100; i++ {
	r := go func(n) { c.send(n) }(i)
	got := c.recv()
	r.wait()
	if got != i { out = -1 }
}
`
)

// benchCompile compiles src once, failing the benchmark if it does not compile.
func benchCompile(b *testing.B, src string) *rumo.Program {
	b.Helper()
	script := rumo.NewScript(rumo.MapFS(map[string][]byte{"main.rumo": []byte(src)}), "main.rumo")
	// fib(35) allocates hundreds of millions of objects, far past the safe
	// default the embedder gets; these benchmarks measure the VM's speed, not
	// the guard, so the limit is lifted here. The compiled program carries it
	// into every Clone.
	script.SetMaxAllocs(-1)
	program, err := script.Compile()
	if err != nil {
		b.Fatalf("compile: %v", err)
	}
	return program
}

// benchRunCompiled times the compile-once/run-many pattern: one clone and one
// run per iteration, from a program that was compiled before the timer started.
func benchRunCompiled(b *testing.B, src string) {
	b.Helper()
	program := benchCompile(b, src)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := program.Clone().Run(); err != nil {
			b.Fatalf("run: %v", err)
		}
	}
}

func BenchmarkFib(b *testing.B) {
	benchRunCompiled(b, benchFibSrc)
}

func BenchmarkFibT(b *testing.B) {
	benchRunCompiled(b, benchFibTSrc)
}

func BenchmarkLoop(b *testing.B) {
	benchRunCompiled(b, benchLoopSrc)
}

func BenchmarkClosure(b *testing.B) {
	benchRunCompiled(b, benchClosureSrc)
}

func BenchmarkArrayAccess(b *testing.B) {
	benchRunCompiled(b, benchArraySrc)
}

func BenchmarkRoutine(b *testing.B) {
	benchRunCompiled(b, benchRoutineSrc)
}

func BenchmarkChannel(b *testing.B) {
	benchRunCompiled(b, benchChannelSrc)
}

// BenchmarkCompile isolates the front end: parse, resolve and emit bytecode for
// the fib script, with no execution.
func BenchmarkCompile(b *testing.B) {
	files := rumo.MapFS(map[string][]byte{"main.rumo": []byte(benchFibSrc)})
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := rumo.NewScript(files, "main.rumo").Compile(); err != nil {
			b.Fatalf("compile: %v", err)
		}
	}
}

// BenchmarkCloneRun is the loop body of benchRunCompiled on its own workload:
// it measures instantiating and running an already-compiled program, which is
// the cost an embedder pays per request.
func BenchmarkCloneRun(b *testing.B) {
	program := benchCompile(b, benchLoopSrc)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		instance := program.Clone()
		if err := instance.Run(); err != nil {
			b.Fatalf("run: %v", err)
		}
	}
}
