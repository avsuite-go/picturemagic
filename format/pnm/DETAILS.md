# Technical details of `format/pnm`

## Measured speed

The times are for a color image of 1920×1080 pixels, on a shared server with four processors.

| Samples | Read | Write |
|---|---|---|
| 8 bits | 6.3 ms | 18 ms |
| 16 bits | 18 ms | 23 ms |
| 10 bits | 26 ms | 26 ms |

Run the benchmarks with `go test -run '^$' -bench . ./format/pnm`.
