package rumo

import (
	"sort"
	"sync"

	"github.com/malivvan/rumo/std/base64"
	"github.com/malivvan/rumo/std/crand"
	"github.com/malivvan/rumo/std/fmt"
	"github.com/malivvan/rumo/std/hex"
	"github.com/malivvan/rumo/std/json"
	"github.com/malivvan/rumo/std/math"
	"github.com/malivvan/rumo/std/os"
	"github.com/malivvan/rumo/std/rand"
	"github.com/malivvan/rumo/std/sys"
	"github.com/malivvan/rumo/std/text"
	"github.com/malivvan/rumo/std/time"
	"github.com/malivvan/rumo/vm"
	"github.com/malivvan/rumo/vm/module"
)

// moduleRegistryMu protects the builtin/source module registries. Direct
// writes to the exported maps bypass the lock and are unsafe; use the
// Register functions instead.
var moduleRegistryMu sync.RWMutex

// BuiltinModules are builtin type standard library modules.
var BuiltinModules = map[string]*module.BuiltinModule{
	"base64": base64.Module,
	"crand":  crand.Module,
	"fmt":    fmt.Module,
	"hex":    hex.Module,
	"json":   json.Module,
	"math":   math.Module,
	"os":     os.Module,
	"rand":   rand.Module,
	"sys":    sys.Module,
	"text":   text.Module,
	"time":   time.Module,
}

// SourceModules are source type standard library modules.
var SourceModules = map[string]*module.SourceModule{
	"enum": module.NewSource(`is_enumerable := func(x) {
  return is_array(x) || is_map(x)
}

is_array_like := func(x) {
  return is_array(x)
}

export {
  // all(x map, fn func(key, value) bool) (result bool)
  // all returns true if the given function 'fn' evaluates to a truthy value on
  // all of the items in 'x'. It returns undefined if 'x' is not enumerable.
  all: func(x, fn) {
    if !is_enumerable(x) { return undefined }

    for k, v in x {
      if !fn(k, v) { return false }
    }

    return true
  },

  // any(x map, fn func(key, value) bool) (result bool)
  // any returns true if the given function 'fn' evaluates to a truthy value on
  // any of the items in 'x'. It returns undefined if 'x' is not enumerable.
  any: func(x, fn) {
    if !is_enumerable(x) { return undefined }

    for k, v in x {
      if fn(k, v) { return true }
    }

    return false
  },

  // chunk(x array, size int) (result array)
  // chunk returns an array of elements split into groups the length of size.
  // If 'x' can't be split evenly, the final chunk will be the remaining elements.
  // It returns undefined if 'x' is not array.
  chunk: func(x, size) {
    if !is_array_like(x) || !size { return undefined }

    numElements := len(x)
    if !numElements { return [] }

    res := []
    idx := 0
    for idx < numElements {
      res = append(res, x[idx:idx+size])
      idx += size
    }

    return res
  },

  // at(x map, key string) (result any)
  // at returns an element at the given index (if 'x' is array) or
  // key (if 'x' is map). It returns undefined if 'x' is not enumerable.
  at: func(x, key) {
    if !is_enumerable(x) { return undefined }

    if is_array_like(x) {
        if !is_int(key) { return undefined }
    } else {
        if !is_string(key) { return undefined }
    }

    return x[key]
  },

  // each(x map, fn func(key, value)) (result undefined)
  // each iterates over elements of 'x' and invokes 'fn' for each element. 'fn' is
  // invoked with two arguments: 'key' and 'value'. 'key' is an int index
  // if 'x' is array. 'key' is a string key if 'x' is map. It does not iterate
  // and returns undefined if 'x' is not enumerable.
  each: func(x, fn) {
    if !is_enumerable(x) { return undefined }

    for k, v in x {
      fn(k, v)
    }
  },

  // filter(x map, fn func(key, value) bool) (result array)
  // filter iterates over elements of 'x', returning an array of all elements 'fn'
  // returns truthy for. 'fn' is invoked with two arguments: 'key' and 'value'.
  // 'key' is an int index if 'x' is array. 'key' is a string key if 'x' is map.
  // It returns undefined if 'x' is not enumerable.
  filter: func(x, fn) {
    if !is_array_like(x) { return undefined }

    dst := []
    for k, v in x {
      if fn(k, v) { dst = append(dst, v) }
    }

    return dst
  },

  // find(x map, fn func(key, value) bool) (result any)
  // find iterates over elements of 'x', returning value of the first element 'fn'
  // returns truthy for. 'fn' is invoked with two arguments: 'key' and 'value'.
  // 'key' is an int index if 'x' is array. 'key' is a string key if 'x' is map.
  // It returns undefined if 'x' is not enumerable.
  find: func(x, fn) {
    if !is_enumerable(x) { return undefined }

    for k, v in x {
      if fn(k, v) { return v }
    }
  },

  // find_key(x map, fn func(key, value) bool) (result any)
  // find_key iterates over elements of 'x', returning key or index of the first
  // element 'fn' returns truthy for. 'fn' is invoked with two arguments: 'key'
  // and 'value'. 'key' is an int index if 'x' is array. 'key' is a string key if
  // 'x' is map. It returns undefined if 'x' is not enumerable.
  find_key: func(x, fn) {
    if !is_enumerable(x) { return undefined }

    for k, v in x {
      if fn(k, v) { return k }
    }
  },

  // map(x map, fn func(key, value) any) (result array)
  // map creates an array of values by running each element in 'x' through 'fn'.
  // 'fn' is invoked with two arguments: 'key' and 'value'. 'key' is an int index
  // if 'x' is array. 'key' is a string key if 'x' is map. It returns undefined
  // if 'x' is not enumerable.
  map: func(x, fn) {
    if !is_enumerable(x) { return undefined }

    dst := []
    for k, v in x {
      dst = append(dst, fn(k, v))
    }

    return dst
  },

  // key(k, v) (result any)
  // key returns the first argument.
  key: func(k, _) { return k },

  // value(k, v) (result any)
  // value returns the second argument.
  value: func(_, v) { return v }
}
`),
}

// AllModuleNames returns a list of all default module names.
func AllModuleNames() []string {
	moduleRegistryMu.RLock()
	defer moduleRegistryMu.RUnlock()
	var names []string
	for name := range BuiltinModules {
		names = append(names, name)
	}
	for name := range SourceModules {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// GetModuleMap returns the module map that includes all modules
// for the given module names.
func GetModuleMap(names ...string) *vm.ModuleMap {
	modules := vm.NewModuleMap()
	moduleRegistryMu.RLock()
	defer moduleRegistryMu.RUnlock()
	for _, name := range names {
		if mod := BuiltinModules[name]; mod != nil {
			modules.AddBuiltinModule(name, mod.Objects())
		}
		if mod := SourceModules[name]; mod != nil {
			modules.AddSourceModule(name, mod.Module())
		}
	}
	return modules
}

// GetExportMap returns the export map of all modules for the given module names.
func GetExportMap(names ...string) map[string]map[string]*module.Export {
	exports := make(map[string]map[string]*module.Export)
	moduleRegistryMu.RLock()
	defer moduleRegistryMu.RUnlock()
	for _, name := range names {
		if mod := BuiltinModules[name]; mod != nil {
			exports[name] = mod.Exports()
		}
		if mod := SourceModules[name]; mod != nil {
			exports[name] = mod.Exports()
		}
	}
	return exports
}

// RegisterBuiltinModule adds or replaces a builtin module in the registry.
func RegisterBuiltinModule(name string, mod *module.BuiltinModule) {
	moduleRegistryMu.Lock()
	BuiltinModules[name] = mod
	moduleRegistryMu.Unlock()
}

// RegisterSourceModule adds or replaces a source module in the registry.
func RegisterSourceModule(name string, mod *module.SourceModule) {
	moduleRegistryMu.Lock()
	SourceModules[name] = mod
	moduleRegistryMu.Unlock()
}

// RemoveBuiltinModule removes a builtin module from the registry.
func RemoveBuiltinModule(name string) {
	moduleRegistryMu.Lock()
	delete(BuiltinModules, name)
	moduleRegistryMu.Unlock()
}

// RemoveSourceModule removes a source module from the registry.
func RemoveSourceModule(name string) {
	moduleRegistryMu.Lock()
	delete(SourceModules, name)
	moduleRegistryMu.Unlock()
}
