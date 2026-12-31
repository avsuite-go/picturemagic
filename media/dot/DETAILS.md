# Reader for diagrams

This package reads the formats DOT and GV of Graphviz. As in ImageMagick, Graphviz calculates the layout and writes an SVG file, and the
[SVG reader](../../format/svg/DETAILS.md) draws this file.

## Graphviz

The package `internal/graphviz` contains Graphviz 12.1.2 as a WebAssembly module. The module `wazero`, which is plain Go, runs it. This has these
effects:

- The layout is the same as that of Graphviz, and no installed program is necessary.
- A diagram cannot read files and cannot use the network. A diagram that makes Graphviz fail gives an error, and the program continues.
- Each diagram has its own memory of not more than 1 GiB.

`wazero` has an interpreter and a compiler. The interpreter is ready after 0.07 seconds, and the compiler after 0.7 seconds. But the layout is about
40 times as fast with the compiled code. Thus files with more than 1024 bytes use the compiler. The program compiles the module at the first
diagram, and not at its start.

| Nodes | Interpreter | Compiled code |
| --- | --- | --- |
| 50 | 0.37 s | 0.008 s |
| 100 | 0.78 s | 0.021 s |
| 200 | 2.36 s | 0.060 s |

These times are without the start.

## Settings

| Setting | Effect |
| --- | --- |
| `dot:layout-engine` | The method for the layout: `dot` (usual), `neato`, `fdp`, `sfdp`, `circo`, `twopi`, `osage` or `patchwork` |
| `density`, `background`, `size` | The same as for SVG files |

## Limits

- The module has no font files. Graphviz then uses its tables for the width of Times, Helvetica and Courier. Other fonts can have a different width
  in the picture.
- The module does not have the triangulation library. Thus the attribute `overlap` with the value `prism` has no effect.
- The attribute `image` has no effect, because a diagram cannot read files.

## Update the module

`graphviz.wasm` is the file `internal/wasm/graphviz.wasm` of the module `github.com/goccy/go-graphviz` 0.2.10. That project has a `Dockerfile` and a
`Makefile` which make the file from the source code of Graphviz and Expat. To update it, copy the file from a newer version, and change the
versions in `LICENSE.MIT`, in this file, and in the `NOTICE` file.
