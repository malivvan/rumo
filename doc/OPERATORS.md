---
title: operators
---

Operators are defined per type. An unsupported combination is a runtime error
(`invalid operation: int + string`), never a host panic.

## Equality

`==` and `!=` compare values within a type. There is no cross-type coercion, so
values of different types are simply unequal:

```golang
1 == 1.0      // false
'a' == 97     // false
"1" == 1      // false
```

- numeric types: value equality, within the same width
- `char`: code point equality
- `string`: byte equality
- `bytes`, `array`, `map`: deep structural equality (cycle-safe), so
  `[1] == [1]` and `{k: 1} == {k: 1}` are `true`
- `bool`: value equality
- `error` and `undefined`: `undefined == undefined` is `true`; two separately
  constructed errors are not equal

## Numeric Arithmetic

| Operators | Types | Result |
|:--|:--|:--|
| `+` `-` `*` `/` | every integer width | the same width (wraps) |
| `%` | every integer width | the same width |
| `+` `-` `*` `/` | `float32`, `float64` | the same float width (`%` is an error) |
| `+` `-` `*` `/` | `int` mixed with a float | `float64` |
| `&` `\|` `^` `&^` `<<` `>>` | every integer width | the same width |

- Operands are **not** implicitly converted between integer widths:
  `int(1) + int8(2)` is an error.
- Integer arithmetic wraps within the width, e.g. `uint8(1) - uint8(2)` is
  `255`.
- Division and modulo by zero are runtime errors.
- Unary minus is undefined for the unsigned types.
- Shift counts are converted to `int`; a negative count yields `0`.

## Comparisons

`<`, `<=`, `>`, `>=` are defined within a type. Unlike equality, ordering does
coerce compatible numeric kinds:

- integer with integer of the same width, float with float
- `int` with a float (`1 < 1.5` is `true`)
- `char` with an integer (`'a' < 98` is `true`)
- `string` with `string`, lexicographically

`array`, `map`, `bytes` and `bool` are not orderable.

## Char

```golang
'a' + 'b'   // char
'a' + 1     // char
1 + 'a'     // char ('b')
'a' - 1     // char ('`')
```

## String

`+` concatenates two strings. Mixing a string with a non-string is an error;
convert explicitly with `string(x)`.

```golang
"a" + "b"   // "ab"
"a" + 1     // runtime error: invalid operation: string + int
```

## Bytes

Only equality is defined, comparing the contents.

## Array

`+` concatenates two arrays and returns a new array.

```golang
[1] + [2]   // [1, 2]
```

## Map

Only equality is defined, comparing keys and values structurally.

## Bool

Only equality is defined.

## Time

Values produced by the `time` module are ordinary maps, so they support `==`
and `!=` (structural equality) but no arithmetic or ordering. Use the module
helpers instead: `time.add`, `time.sub`, `time.after`, `time.before`.

```golang
time := import("time")

t := time.now()
time.add(t, time.second)   // t + 1s
time.after(t, time.now())  // false
```

See [TYPES.md](TYPES.md) for the full type model and [BUILTINS.md](BUILTINS.md)
for the conversion and predicate builtins.
