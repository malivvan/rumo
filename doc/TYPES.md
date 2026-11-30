---
title: types
---

Every value in rumo has a type. `type_name(x)` returns the name used by the
runtime (the middle column below).

## Value Types

| Builtin constructor | `type_name` | Go representation | Notes |
|:--|:--|:--|:--|
| `byte(x)`         | `byte`         | `byte`          | Stored as a Go byte but read and printed as a signed 8-bit integer. |
| `int8(x)`         | `int8`         | `int8`          | |
| `uint8(x)`        | `uint8`        | `uint8`         | |
| `int16(x)`        | `int16`        | `int16`         | |
| `uint16(x)`       | `uint16`       | `uint16`        | |
| `int32(x)`        | `int32`        | `int32`         | |
| `int(x)`, `int64(x)` | `int`       | `int64`         | 64-bit signed integer; `int` is the default integer type. |
| `uint(x)`         | `uint`         | `uint32`        | 32-bit unsigned integer. `is_uint32` tests this type. |
| `uint64(x)`       | `uint64`       | `uint64`        | |
| `float32(x)`      | `float32`      | `float32`       | |
| `float(x)`, `float64(x)`, `double(x)` | `float64` | `float64` | Float literals such as `1.5` are `float64`. |
| `bool(x)`         | `bool`         | `bool`          | |
| `char(x)`, `rune(x)` | `char`      | `rune`          | A single Unicode code point. |
| `string(x)`       | `string`       | `string`        | Immutable. |
| `bytes(x)`, `bytes(n)` | `bytes`    | `[]byte`        | `bytes(n)` allocates n zero bytes (bounded by `MaxBytesLen`). |
| `array(x)`        | `array`        | `[]Object`      | |
| `map(x)`          | `map`          | `map[string]Object` | Keys are always strings. |
| `error(x)`        | `error`        | wrapped `Object` | The payload is reachable as `err.value`. |
| —                 | `chan`         | channel object  | Created by `chan([size])`. |
| —                 | `compiled-function` | script function | Functions and closures defined in rumo source. |
| —                 | `builtin-function:<name>` | Go function | Builtins exposed to scripts. |
| `undefined`       | `undefined`    | singleton       | Also the result of a function with no return value. |

Type conversions are total: a failed conversion returns `undefined` (or the
optional second argument, e.g. `int(x, 0)`), it never raises an error.

## Object.IsFalsy()

Conditions (`if`, `&&`, `||`, `!`) evaluate values through
`Object.IsFalsy()`:

| Type | Falsy when |
|:--|:--|
| `byte`, `int8`, `uint8`, `int16`, `uint16`, `int32`, `int`, `uint`, `uint64`, `char` | the value is `0` |
| `float32`, `float64` | the value is `0` or `NaN` |
| `bool` | the value is `false` |
| `string`, `bytes`, `array`, `map` | the container is empty |
| `error` | always |
| `undefined` | always |

## Conversion Builtins

`string`, `int`, `int8`, `int16`, `int32`, `int64`, `uint`, `uint8`, `uint16`,
`uint64`, `byte`, `float`, `float32`, `float64`, `double`, `char`, `rune`,
`bool`, `bytes`, `error`, `array`, `map`.

The optional second argument is the fallback value:

```golang
a := int("nope")     // undefined
b := int("nope", 0)  // 0
```

## Type Predicate Builtins

`is_int`, `is_int8`, `is_int16`, `is_int32`, `is_int64`, `is_uint`,
`is_uint8`, `is_uint16`, `is_uint32`, `is_uint64`, `is_byte`, `is_float`,
`is_float32`, `is_float64`, `is_double`, `is_string`, `is_bool`, `is_char`,
`is_rune`, `is_bytes`, `is_array`, `is_map`, `is_error`, `is_undefined`,
`is_function`, `is_callable`, `is_iterable`.

- `is_float` accepts both float widths; `is_float32` and `is_float64` test one
  width each, and `is_double` is an alias of `is_float64`.
- `is_int64` is an alias of `is_int`, `is_rune` of `is_char`, and `is_uint32`
  tests the 32-bit `uint` type.

## Operators and Errors

Invalid operand combinations raise a runtime error — they never panic the host
process:

```text
Runtime Error: invalid operation: int + string
Runtime Error: division by zero
Runtime Error: invalid index type: string
```

- **Arithmetic** (`+`, `-`, `*`, `/`, `%`) is defined per type. Operands are
  not implicitly converted between types: `int(1) + uint8(1)` and
  `true + 1` are errors, and `1.5 % 2.0` is an error because `%` is
  integer-only.
- **Division and modulo** by zero are runtime errors.
- **Mixed-width arithmetic** wraps within the operand type, e.g.
  `uint8(1) - uint8(2)` is `255`.
- **Unary minus** is undefined for the unsigned types.
- **Comparisons** do not coerce: `1 == 1.0` is `false`, and comparing values of
  different types is simply unequal. `array` and `map` compare by value
  (cycle-safe deep equality), so `[1] == [1]` and `{k: 1} == {k: 1}` are `true`.
- **Shifts** convert the right operand to `int`; a negative shift count yields
  `0`.
- **Indexing** an array or string out of range — including a negative index —
  returns `undefined`, as does a missing map key or a map lookup with a
  non-string key. A string must be indexed with an integer (`invalid index
  type` otherwise). A map *literal* with a non-string key is a runtime error.
  String indexing returns a `char`; bytes indexing returns an `int`.

See [BUILTINS.md](BUILTINS.md) for the full builtin reference and
[OPERATORS.md](OPERATORS.md) for the operator tables.
