---
title: Standard Library - hash
---

## Import

```golang
hash := import("hash")
```

## Functions

- `sha256(data bytes|string) => bytes`: SHA-256 digest
- `sha1(data bytes|string) => bytes`: SHA-1 digest
- `md5(data bytes|string) => bytes`: MD5 digest
- `hmac_sha256(key bytes|string, data bytes|string) => bytes`: HMAC-SHA-256
