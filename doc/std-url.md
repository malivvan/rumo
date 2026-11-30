---
title: Standard Library - url
---

## Import

```golang
url := import("url")
```

## Functions

- `query_escape(s string) => string`: escapes a query component
- `query_unescape(s string) => error`: unescapes a query component
- `path_escape(s string) => string`: escapes a path segment
- `path_unescape(s string) => error`: unescapes a path segment
