---
title: builtins
---

## format

Returns a formatted string. The first argument must be a String object. See
[FORMAT.md](FORMAT.md) for more
details on formatting.

```golang
a := [1, 2, 3]
s := format("Foo: %v", a) // s == "Foo: [1, 2, 3]"
```

## len

Returns the number of elements if the given variable is array, string, bytes,
map, or a range object.

```golang
v := [1, 2, 3]
l := len(v) // l == 3
```

## copy

Creates a copy of the given variable. `copy` function calls `Object.Copy`
interface method, which is expected to return a deep-copy of the value it holds.

```golang
v1 := [1, 2, 3]
v2 := v1
v3 := copy(v1)
v1[1] = 0
fmt.print(v2[1]) // "0"; 'v1' and 'v2' referencing the same array
fmt.print(v3[1]) // "2"; 'v3' not affected by 'v1'
```

## append

Appends object(s) to an array (first argument) and returns a new array object.
(Like Go's `append` builtin.) Currently, this function takes array type only.

```golang
v := [1]
v = append(v, 2, 3) // v == [1, 2, 3]
```

## delete

Deletes the element with the specified key from the map type.
First argument must be a map type and second argument must be a string type.
(Like Go's `delete` builtin except keys are always string).
`delete` returns `undefined` value if successful and it mutates given map.

```golang
v := {key: "value"}
delete(v, "key") // v == {}
```

```golang
v := {key: "value"}
delete(v, "missing") // v == {"key": "value"}
```

```golang
delete({}) // runtime error, second argument is missing
delete({}, 1) // runtime error, second argument must be a string type
```

## splice

Deletes and/or changes the contents of a given array and returns
deleted items as a new array. `splice` is similar to
JS `Array.prototype.splice()` except splice is a builtin function and
first argument must an array. First argument must be an array, and
if second and third arguments are provided those must be integers
otherwise runtime error is returned.

Usage:

`deleted_items := splice(array[, start[, delete_count[, item1[, item2[, ...]]]])`

```golang
v := [1, 2, 3]
items := splice(v, 0) // items == [1, 2, 3], v == []
```

```golang
v := [1, 2, 3]
items := splice(v, 1) // items == [2, 3], v == [1]
```

```golang
v := [1, 2, 3]
items := splice(v, 0, 1) // items == [1], v == [2, 3]
```

```golang
// deleting
v := ["a", "b", "c"]
items := splice(v, 1, 2) // items == ["b", "c"], v == ["a"]
// splice(v, 1, 3) or splice(v, 1, 99) has same effect for this example
```

```golang
// appending
v := ["a", "b", "c"]
items := splice(v, 3, 0, "d", "e") // items == [], v == ["a", "b", "c", "d", "e"]
```

```golang
// replacing
v := ["a", "b", "c"]
items := splice(v, 2, 1, "d") // items == ["c"], v == ["a", "b", "d"]
```

```golang
// inserting
v := ["a", "b", "c"]
items := splice(v, 0, 0, "d", "e") // items == [], v == ["d", "e", "a", "b", "c"]
```

```golang
// deleting and inserting
v := ["a", "b", "c"]
items := splice(v, 1, 1, "d", "e") // items == ["b"], v == ["a", "d", "e", "c"]
```


## freeze
Freezes an object. Frozen objects are immutable and their content cannot be changed.

```golang
v := freeze([1, 2, 3])
v[0] = 0 // runtime error, frozen objects cannot be modified
```

## melt

Melts a frozen object. After melting, the object becomes mutable again.

```golang
v := freeze([1, 2, 3])
v = melt(v)
v[0] = 0 // works fine, 'v' is mutable again
```

## type_name

Returns the type_name of an object.

```golang
type_name(1) // int
type_name("str") // string
type_name([1, 2, 3]) // array
```

## string

Tries to convert an object to string object. See
[Runtime Types](TYPES.md)
for more details on type conversion.

```golang
x := string(123) //  x == "123"
```

Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to string. Note that the second argument does not
have to be string.

```golang
v = string(undefined, "foo")  // v == "foo"
v = string(undefined, false)  // v == false
```
## byte
Tries to convert an object to byte object. See [this](TYPES.md) for more details on type conversion.

```golang
v := byte("123") //  v == 123
```

Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to byte. Note that the second argument does not have
to be byte.

```golang
v = byte(undefined, 10)    // v == 10
v = byte(undefined, false) // v == false
```

## int8
Tries to convert an object to int8 object. See [this](TYPES.md) for more details on type conversion.

```golang
v := int8("123") //  v == 123
``` 

Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to int8. Note that the second argument does not have
to be int8.

```golang
v = int8(undefined, 10)    // v == 10
v = int8(undefined, false) // v == false
```

## int16
Tries to convert an object to int16 object. See [this](TYPES.md) for more details on type conversion.

```golang
v := int16("123") //  v == 123
``` 

Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to int16. Note that the second argument does not have to be int16. 

```golang
v = int16(undefined, 10)    // v == 10
v = int16(undefined, false) // v == false
```

## int32
Tries to convert an object to int32 object. See [this](TYPES.md) for more details on type conversion.

```golang
v := int32("123") //  v == 123
```

Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to int32.

```golang
v = int32(undefined, 10)    // v == 10
v = int32(undefined, false) // v == false
```
## uint
Tries to convert an object to uint object. See [this](TYPES.md) for more details on type conversion.

```golang
v := uint("123") //  v == 123
``` 

Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to uint. Note that the second argument does not have to be uint.
```golang
v = uint(undefined, 10)    // v == 10
v = uint(undefined, false) // v == false
```

## uint8
Tries to convert an object to uint8 object. See [this](TYPES.md) for
more details on type conversion.

```golang
v := uint8("123") //  v == 123
``` 

Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to uint8. Note that the second argument does not have
to be uint8.

```golang
v = uint8(undefined, 10)    // v == 10
v = uint8(undefined, false) // v == false
```

## uint16
Tries to convert an object to uint16 object. See [this](TYPES.md) for
more details on type conversion.

```golang
v := uint16("123") //  v == 123
```
Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to uint16. Note that the second argument does not have
to be uint16.

```golang
v = uint16(undefined, 10)    // v == 10
v = uint16(undefined, false) // v == false
```
    
## uint64
Tries to convert an object to uint64 object. See [this](TYPES.md) for
more details on type conversion.

```golang
v := uint64("123") //  v == 123
```
Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to uint64. Note that the second argument does not have to be uint64.

```golang
v = uint64(undefined, 10)    // v == 10
v = uint64(undefined, false) // v == false
```
## int
Tries to convert an object to int object. See [this](TYPES.md) for more details on type conversion.

```golang
v := int("123") //  v == 123
```
Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to int. Note that the second argument does not have to be int.
```golang
v = int(undefined, 10)    // v == 10
v = int(undefined, false) // v == false
```

## int64
Tries to convert an object to int64 object. See [this](TYPES.md) for
more details on type conversion.

```golang
v := int64("123") //  v == 123
``` 
Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to int64. Note that the second argument does not have
to be int64.

## bool

Tries to convert an object to bool object. See[this](TYPES.md) for more details on type conversion.

```golang
v := bool(1) //  v == true
```

## float
Tries to convert an object to float object. See [this](TYPES.md) for more details on type conversion.

```golang
v := float("19.84") //  v == 19.84
```
Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to float. Note that the second argument does not
have to be float.

```golang
v = float(undefined, 19.84)    // v == 19.84
v = float(undefined, false)    // v == false
```

## float32
Tries to convert an object to float32 object. See [this](TYPES.md) for more details on type conversion.

```golang
v := float32("19.84") //  v == 19.84
```

Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to float32.

```golang
v = float32(undefined, 19.84) // v == 19.84
v = float32(undefined, false) // v == false
```

## double
Tries to convert an object to double object. See [this](TYPES.md) for more details on type conversion.

```golang
v := double("19.84") //  v == 19.84
```

Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to double. Note that the second argument does not
have to be double.

```golang
v = double(undefined, 19.84)    // v == 19.84
v = double(undefined, false)    // v == false
```

## float64
Tries to convert an object to float64 object. It is an alias of `double`.

```golang
v := float64("19.84") //  v == 19.84
```

Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to float64.

```golang
v = float64(undefined, 19.84) // v == 19.84
v = float64(undefined, false) // v == false
```

## rune
Tries to convert an object to char object. See [this](TYPES.md) for more details on type conversion.

```golang
v := rune(89) //  v == 'Y'
```

Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to rune. Note that the second argument does not
have to be rune.

```golang
v = rune(undefined, 'X')    // v == 'X'
v = rune(undefined, false)  // v == false
```

## char
Tries to convert an object to char object. It is an alias of `rune`.

```golang
v := char(89) //  v == 'Y'
```

Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to char.

```golang
v = char(undefined, 'X')    // v == 'X'
v = char(undefined, false)  // v == false
```

## bytes
Tries to convert an object to bytes object. See [this](TYPES.md) for more  details on type conversion.

```golang
v := bytes("foo") //  v == [102 111 111]
```

Optionally it can take the second argument, which will be returned if the first
argument cannot be converted to bytes. Note that the second argument does not
have to be bytes.

```golang
v = bytes(undefined, bytes("foo"))    // v == bytes("foo")
v = bytes(undefined, false)           // v == false
```

If you pass an int to `bytes()` function, it will create a new byte object with
the given size.

```golang
v := bytes(100)
```

## error

Wraps an object in an `error` value. The payload stays reachable through the
`.value` selector.

```golang
e := error("oops")
is_error(e)     // true
e.value         // "oops"
```

## array

Returns the argument if it is a mutable array. A frozen array is returned as a
mutable shallow copy. Any other value returns `undefined` (or the optional
second argument).

```golang
v := array([1, 2, 3])       // v == [1, 2, 3]
array(1)                    // undefined
array(1, [])                // []
```

## map

Returns the argument if it is a mutable map. A frozen map is returned as a
mutable shallow copy. Any other value returns `undefined` (or the optional
second argument).

```golang
v := map({a: 1})            // v == {a: 1}
map(1)                      // undefined
map(1, {})                  // {}
```

## range

Returns an iterable range object. `range(start, stop)` and
`range(start, stop, step)` are supported; `step` must be greater than 0.

```golang
for i in range(0, 5, 2) { fmt.print(i) } // 024
len(range(0, 5))                         // 5
```

## args

Returns the script's argument list as an array of strings, as set by the host
(`Program.SetArgs`) or the CLI (arguments after `--`).

```golang
args() // ["script.rumo", "foo"]
```

## stop

Stops the current routine (and its descendant routines). See
[routine](ROUTINE.md).

## chan

Creates a channel. See [chan](CHAN.md) for the full channel surface.

```golang
ch := chan(8) // buffered channel with capacity 8
```

## is_string
Returns `true` if the object's type is string. Or it returns `false`.

## is_int
Returns `true` if the object's type is int. Or it returns `false`.

## is_int8
Returns `true` if the object's type is int8. Or it returns `false`.

## is_int16
Returns `true` if the object's type is int16. Or it returns `false`.

## is_int32
Returns `true` if the object's type is int32. Or it returns `false`.

## is_int64
Returns `true` if the object's type is int64. Or it returns `false`.

## is_uint
Returns `true` if the object's type is uint. Or it returns `false`.

## is_uint8
Returns `true` if the object's type is uint8. Or it returns `false`.

## is_uint16
Returns `true` if the object's type is uint16. Or it returns `false`.

## is_uint32
Returns `true` if the object's type is uint32. Or it returns `false`.

## is_uint64
Returns `true` if the object's type is uint64. Or it returns `false`.   

## is_byte
Returns `true` if the object's type is byte. Or it returns `false`.

## is_bool
Returns `true` if the object's type is bool. Or it returns `false`.

## is_float
Returns `true` if the object's type is a float, of either width
(`float32` or `float64`). Or it returns `false`.

## is_float32
Returns `true` if the object's type is float32. Or it returns `false`.

## is_float64
Returns `true` if the object's type is float64. Or it returns `false`.

## is_double
Returns `true` if the object's type is double. Or it returns `false`.

## is_rune
Returns `true` if the object's type is rune. Or it returns `false`.

## is_char
Returns `true` if the object's type is char. It is an alias of `is_rune`.

## is_bytes
Returns `true` if the object's type is bytes. Or it returns `false`.

## is_error
Returns `true` if the object's type is error. Or it returns `false`.

## is_undefined
Returns `true` if the object's type is undefined. Or it returns `false`.

## is_function
Returns `true` if the object's type is function or closure. Or it returns
`false`. Note that `is_function` returns `false` for builtin functions and
user-provided callable objects.

## is_callable
Returns `true` if the object is callable (e.g. function, closure, builtin
function, or user-provided callable objects). Or it returns `false`.

## is_array
Returns `true` if the object's type is array. Or it returns `false`.

## is_map
Returns `true` if the object's type is map. Or it returns `false`.

## is_iterable
Returns `true` if the object's type is iterable: array, map, string, bytes and
range objects are iterable types in rumo.

## is_frozen
Returns `true` if the object is frozen. Or it returns `false`. Frozen objects are
immutable and their content cannot be changed.