package parser_test

import (
	"testing"

	"github.com/malivvan/rumo/vm/parser"
)

const benchmarkSource = `sum := func(values) {
	total := 0
	for _, value in values {
		if value > 0 {
			total += value
		} else {
			total -= value
		}
	}
	return total
}
result := sum([1, 2, 3, 4, 5, 6, 7, 8, 9])
`

func BenchmarkParse(b *testing.B) {
	src := []byte(benchmarkSource)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		files := parser.NewFileSet()
		file := files.AddFile("benchmark.rumo", -1, len(src))
		if _, err := parser.NewParser(file, src, nil).ParseFile(); err != nil {
			b.Fatal(err)
		}
	}
}
