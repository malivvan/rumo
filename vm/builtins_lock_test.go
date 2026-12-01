package vm

import (
	"context"
	"sync"
	"testing"
)

// TestBuiltinAppendLenConcurrent exercises builtinAppend and builtinLen on the
// same array from many goroutines. It is meaningful under -race: both must hold
// the array lock while reading its backing slice.
func TestBuiltinAppendLenConcurrent(t *testing.T) {
	ctx := context.Background()
	arr := &Array{Value: []Object{&Int{Value: 0}}}

	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				if _, err := builtinAppend(ctx, arr, &Int{Value: int64(j)}); err != nil {
					t.Errorf("append: %v", err)
					return
				}
				if _, err := builtinLen(ctx, arr); err != nil {
					t.Errorf("len: %v", err)
					return
				}
				if _, err := builtinDelete(ctx, arr, &String{Value: "x"}); err == nil {
					// delete on a non-map must fail; just exercising the path.
					return
				}
			}
		}()
	}
	wg.Wait()
}
