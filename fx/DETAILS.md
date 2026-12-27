# Technical details of `fx`

`fx` calculates an image from an expression, such as `(u+v)/2`. The options `-fx` and `+fx` and the percent escapes `%[fx:…]`,
`%[pixel:…]` and `%[hex:…]` use it.

`fx.Compile` changes the text into a `Program`. A program is a list of instructions in postfix order. `Program.Apply` does the
instructions for each selected channel of each pixel. `Program.Value` does them for one channel of one pixel.

| File | Contents |
|---|---|
| `names.go` | The names of the operators, the functions, the constants and the values of an image |
| `compile.go` | The compiler |
| `machine.go` | The machine that does the instructions |

## Order of the pixels

A variable keeps its value from one pixel to the next. If an expression reads a variable before it gives a value to it, the result
depends on the pixel before. `Compile` finds these expressions, and `Apply` then uses one processor and the order of the C program. It
does the same for `rand` and `debug`. For all other expressions, each processor has its own machine and calculates some of the rows.

## Differences from ImageMagick

On x86 processors with Linux, ImageMagick calculates expressions with 80 bits. The port calculates with 64 bits on all systems. On
Windows, ImageMagick also uses 64 bits. The samples of the results agree in the tests, but a function that makes an integer can show the
difference. For example, `int((1-0.9)*10)` is 1 with 80 bits and 0 with 64 bits.

The words of the messages are different.

## Measured speed

The times are for color images with 1920×1080 pixels, on a shared server with four processors. The C program uses one processor, and its
times include the time to read the files.

| Expression | Port | C program |
|---|---|---|
| `u*0.5+v*0.5` | 117 ms | 469 ms |
| `(p[-1,0]+p[1,0]+p[0,-1]+p[0,1])/4` | 202 ms | 1584 ms |
| `xx=i/w-0.5;yy=j/h-0.5;rr=hypot(xx,yy);u*(1-rr)` | 205 ms | 826 ms |
| `u.p{i/2,j/2}` | 171 ms | 660 ms |

`p[-1,0]` always reads a full position. If the image has no transparent pixels, the machine then reads the sample directly and does not
interpolate. This made the second expression 2.5 times as fast.
