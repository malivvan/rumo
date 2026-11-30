---
title: Standard Library - path
---

## Import

```golang
path := import("path")
```

## Functions

- `join(parts array(string)`: ) (result string)  joins path elements
- `base(p string) => string`: last element of a path
- `dir(p string) => string`: all but the last element
- `clean(p string) => string`: shortest equivalent path
- `ext(p string) => string`: file extension
- `is_abs(p string) => bool`: whether the path is absolute
