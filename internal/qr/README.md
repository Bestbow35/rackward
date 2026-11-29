# internal/qr — M24 (decision 0039)
A QR code encoder (ISO/IEC 18004) for the labels' links. No dependency.

- `Encode(text)`: byte mode, error correction level M, the smallest of versions 1–10 that fits (≤ 213 bytes, else
  `ErrTooLong`); the mask with the lowest penalty (the standard's four rules). `Code.Dark(x, y)`, `Code.Rows()`.
- Tests: the standard's worked Reed–Solomon example, format and version bits against the published tables, capacities,
  function patterns, and a round trip that reads the data back out of the matrix (unmask, zig-zag, de-interleave,
  check every block's ECC).
