// Copyright 2026 The PictureMagic authors
//
// Licensed under the ImageMagick License (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://imagemagick.org/license/
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific
// language governing permissions and limitations under the License.

package fx

import (
	"fmt"
	"math"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/transform"
)

// correct has expressions that the C program accepts. There is one expression in each line.
const correct = `u
u*0.5+v*.5
(u+v)/2-0.1
-u+1
u.r
u.a
u.k
u.this
u.hue+u.saturation*2+u.lightness
v.hue
v.intensity
u.intensity
hue
saturation
lightness
intensity
luma
luminance*2
r+g-b
c+m+y+k
a
o
i/w
j/h
i+j*w
w+h+n+t+z
p
p[1,0]
p[-1,-2].g
p{2,1}
p{2,1}.b
p{1.25,2.75}
p[0.5,.25].r
p{i/2,j/2}
p[1,1].hue
p[1,1].intensity
p{50,-70}
p[1]
p[,1]+0
p{3,2}.this
u[1]
u[-1]
u[1].r
u[0].g
u[t+1].b
u.p{1,2}
u.p[1,2].r
u[1].p[-1,0]
u[1].p{1.5,2}.b
v.p{1,1}
v.p[1,0].saturation
v.p[1,0].intensity
s.p[1,0]
s
s.g
s.mean
mean
mean.g
maxima
minima.r
median.b
median
u.mean
u.mean.g
v.standard_deviation
v.standard_deviation.this
u[1].skewness/10
kurtosis
u.w/v.w
v.h
u.depth
depth.r
u.page.width
page.x+page.y+page.height
resolution.x
u.resolution.y
printsize.x
printsize.y
quality
u*pi/e+phi
quantumrange*quantumscale
MaxRGB*epsilon
opaque-transparent
U*0.25
1/3
2^3
u^2
2^u^0.5
-2^2
!u
!0
~3
-(-u)
- - u
u>0.5
u<v
u<=v
u>=0.5
u==u
u!=v
u>0.3&&u<0.7
u<0.3||u>0.7
u<.3?0:u>.7?1:u
(u<.3)?v:u
u>0.5?1:0
7%4
7.6%-3.2
-7%4
6&3
6|3
1<<3
40>>2
1.4<<1.2
5k/8k
5Ki
3c+2h/1000+1K
2m+500u+3M/1G
2n*1G
0x1F/64
1e-1
.5e0
2*3+4*5-6/7
abs(-u)
acos(u)
acosh(1+u)
airy(u*3)
airy(0)
alt(i)
asin(u)
asinh(u)
atan(u)
atanh(u/2)
atan2(u,v)
ceil(u*3)
channel(.1,.2,.3,.4,.5)
channel(1,u,0)
channel(.5)
clamp(u*3-1)
cos(u)
cosh(u)
drc(u,0.5)
erf(u)
exp(-u)
floor(u*9)
gauss(u)
gcd(12,18)
gcd(1.5,-0.25)
hypot(u,v)
int(u*9)/9
isnan(sqrt(-1))
isnan(u)
j0(u*9)
j1(u*9)
jinc(u*9)
jinc(0)
ln(u+1)
log(u+1)
logtwo(u+1)
max(u,v)
min(u,0.5)
mod(u*10,3)
mod(-7,3)
mod(u,0)
not(u)
not(0)
pow(u,2.2)
pow(-8,0.5)
round(u*9)/9
sign(u-.5)
sin(u*pi)
sinc(u*3)
sinc(0)
sinh(u)
sqrt(u)
sqrt(-u)
squish(u*8-4)
tan(u)
tanh(u)
trunc(u*9-4)
if(u>0.5,u,v)
if(u>.5,1,)+0
if(,1,u)
aa=u;aa*aa
aa=u;bb=v;aa*bb
xx=yy=u;xx+yy
aa=u;aa+=v;aa/2
aa=u;aa-=v;aa
aa=u;aa*=2;aa
aa=u;aa/=2;aa
aa=3;aa++;aa/9
aa=3;aa--;aa/9
aa=3;aa++
aa=u;-aa+1
aa=u;AA
aa=u
aa=u;aa>.5?aa:0
aa=u;1-aa^2
xx=u.r;yy=u.g;zz=xx*yy;zz+xx
aa=0;for(bb=0,bb<5,aa+=bb*u;bb++);aa/9
for(aa=0,aa<9,aa++)
for(aa=0,aa<9,aa++)+2
aa=0;while(aa<5,aa++);aa/9
aa=0;do(aa++,aa<5);aa/9
aa=0;do(aa<5,aa++);aa/9
aa=0;while(aa<3,aa+=1)+0.1
aa=0;for(ii=-1,ii<=1,for(jj=-1,jj<=1,aa+=p[ii,jj];jj++);ii++);aa/9
if(i==0,ww=0,ww=u);ww
if(i==0,ww=u);0
(p[-1,0]+p[1,0]+p[0,-1]+p[0,1])/4
red
blue*u
#ff8000
#f80
#ff800080
rgb(10%,20%,30%)
rgba(10%,20%,30%,0.4)
hsl(120,50%,50%)
lab(50,10,10)
cmyk(10%,20%,30%,40%)
gray50
gray(50%)
skyblue+0.1
 u  *  0.5 
u;
0.5;u
u; ;v
u;v
(u;v)
((u))
u.mean.r+u
sin(cos(tan(u)))
debug(u)*0+u
%[fx:3]/9
magicktime()>1e9
`

// wrong has expressions that the C program does not accept. There is one expression in each line.
const wrong = `1/0
u/(v*0)
u%0.2
aa=1;aa/=0;aa
foo
u*
(u
sin(u
sin()
sin
sin(1,2)
atan2(1)
u+
x9
u[7]
u[-3]
u.p[1,
u.zz
u.mean.hue
u.w.r
u.all
p.mean
u.r.g
u.mean.r.g
abc=1; abd
#zz
#ff8
p{1,2
p{1,2]
channel(1,2,3,4,5,6)
if(u,1)
if(u,1,2,3)
mean.zz
mean.hue
w.r
page
page.z
printsize.width
5=3
u=3
u+=3
%[zz]
%[colorspace]
%[fx:3
icc-color
lab
gray
lab(1,2
aa=
aa+=1
aa=1;aa++u
aa=1;++aa
aa=1;aa--1
++
--u
u--1
3)
u)
]
u]
epoch(3)
epoch(%[fx:3])
1<<90
1<<-3
u0
up
sp
vp
u?1
u:1
u?1:2:3
u?1?2:3
1 2
u v
-aa
!
rand
rand(1)
aa=!
u*-
(~
u.
u..r
$
{u}
"u"
u,v
()
`

// setting returns the text for the escape that the tests use.
func setting(escape string) string {
	return map[string]string{"%[fx:3]": "3", "%[colorspace]": "sRGB"}[escape]
}

// TestApply compares the results of expressions with those of the C program.
func TestApply(t *testing.T) {
	program := reftest.Find(t)
	kinds := reftest.Kinds(t, 7, 5)
	kinds["color"].Page = raster.Page{Width: 20, Height: 30, X: 3, Y: -4}
	lists := map[string][]*raster.Image{
		"color":      {kinds["color"], reftest.Noise(t, 5, 7, raster.SRGB)},
		"alpha":      {kinds["color alpha"], kinds["gray"], kinds["color"]},
		"gray":       {kinds["gray alpha"], kinds["color"]},
		"ink":        {reftest.Noise(t, 7, 5, raster.CMYK), reftest.Noise(t, 3, 3, raster.CMYK, raster.Alpha)},
		"plain gray": {kinds["gray"], kinds["gray"]},
	}
	for name, list := range lists {
		for _, text := range strings.Split(correct+wrong, "\n") {
			if text == "" || text == "u.a" && name == "gray" {
				continue
			}
			t.Run(name+"/"+text, func(t *testing.T) {
				t.Parallel()
				check(t, program, list, text, "default", transform.VirtualEdge, transform.InterpolateUnknown)
			})
		}
	}
	for _, virtual := range []transform.VirtualPixel{transform.VirtualMirror, transform.VirtualTransparent, transform.VirtualBlack} {
		for method := transform.InterpolateUnknown; method <= transform.InterpolateSpline; method++ {
			for _, text := range []string{"p[.6,-1.3]", "p{0.3,2.8}.r", "v.p[1.5,2]", "u.p[-.9,-.5].intensity", "u[1].p{i/2,j/3}.hue"} {
				t.Run(fmt.Sprintf("%v/%v/%s", virtual, method, text), func(t *testing.T) {
					t.Parallel()
					check(t, program, lists["alpha"], text, "RGA", virtual, method)
				})
			}
		}
	}
}

// check compares one result with the result of the C program.
//
// Parameters:
//   - list: the images.
//   - text: the expression.
//   - channels, virtual, method: the settings.
func check(t *testing.T, program reftest.Program, list []*raster.Image, text, channels string, virtual transform.VirtualPixel,
	method transform.Interpolation) {
	t.Helper()
	selection, _ := raster.ParseSelection(channels)
	o := Options{Property: setting}
	for _, m := range list {
		if m.Page.Width == 0 { // The C program sets the page when it reads the file.
			copied := *m
			copied.Page.Width, copied.Page.Height = m.Width(), m.Height()
			m = &copied
		}
		o.Images = append(o.Images, Image{Image: m, Channels: selection, Virtual: virtual, Interpolation: method})
	}
	var got *raster.Image
	p, err := Compile(text, o)
	if err == nil {
		got, err = p.Apply()
	}
	if err == ErrEmpty {
		got, err = list[0], nil
	}
	var files []string
	for _, m := range list {
		files = append(files, reftest.File(t, m))
	}
	args := append(files, "-limit", "thread", "1", "-virtual-pixel", virtual.String(), "-interpolate", method.String(), "-channel", channels,
		"-fx", text)
	if method == transform.InterpolateUnknown {
		args = append(files, "-limit", "thread", "1", "-virtual-pixel", virtual.String(), "-channel", channels, "-fx", text)
	}
	if _, failed := program.Try(nil, append(args, "null:")...); failed != nil {
		if err == nil {
			t.Fatal("the C program does not accept this expression")
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	command := args[len(files):]
	want := program.ApplyList(t, list, append(command, "+channel")...)
	n := len(got.Channels())
	for i, w := range want[0].Pix {
		g := float32(raster.Max)
		if c := raster.Channel(i % 5); c == raster.Black && !got.Has(c) {
			g = 0
		} else if c < raster.Black && got.Offset(c) < 0 {
			g = got.Pix[i/5*n]
		} else if got.Has(c) {
			g = got.Pix[i/5*n+got.Offset(c)]
		}
		if d := math.Abs(float64(g - w)); d > 1e-6*max(raster.Max, math.Abs(float64(w))) {
			t.Fatalf("sample %d is %v, not %v", i, g, w)
		}
	}
}
