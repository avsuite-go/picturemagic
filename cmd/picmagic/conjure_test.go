// Copyright 1999 ImageMagick Studio LLC, a non-profit organization dedicated to making software imaging solutions freely
// available.
// Copyright 2026 The PictureMagic authors
//
// Licensed under the ImageMagick License (the "License"); you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//	https://imagemagick.org/license/
//
// Unless required by applicable law or agreed to in writing, software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied. See the License for the specific

package main

import (
	"os"
	"strings"
	"testing"

	"github.com/avsuite-go/picturemagic/internal/reftest"
)

// operations are the elements between <read> and <write> of a script, one script in each line.
const operations = `
<append/>
<append stack="true"/>
<autoorient/>
<blur/>
<blur radius="0" sigma="2"/>
<blur geometry="2x1.5" channel="red,blue"/>
<blur sigma="1.9"/>
<blur geometry="3"/>
<border width="3" height="2"/>
<border width="3"/>
<border geometry="2x3" fill="red"/>
<border geometry="4" compose="copy"/><border width="1" height="1"/>
<colorize/>
<colorize fill="blue" blend="30"/>
<colorize fill="blue" blend="30/20/10"/>
<charcoal/>
<charcoal radius="1" sigma="1.5"/>
<chop/>
<chop geometry="3x2+1+1"/>
<chop width="2" height="0" x="3"/>
<comment> Two words </comment>
<label>A &lt;b&gt; %w</label>
<contrast/>
<contrast sharpen="true"/>
<crop/>
<crop geometry="5x4+1+2"/>
<crop geometry="5x4"/>
<crop geometry="50%"/>
<crop width="4" x="2"/>
<crop geometry="5x4+90+90"/>
<cycle-colormap display="2"/>
<despeckle/>
<draw primitive="rectangle" points="2,2 8,6"/>
<draw primitive="line" points="0,0 9,7" stroke="red" strokewidth="2.7" fill="none"/>
<draw fill="blue" primitive="circle" points="5,5 5,2" antialias="false"/>
<draw fill="lime" primitive="path" points="M 1,1 L 9,3 L 4,9 Z"/>
<draw fill="red" primitive="rectangle 1,1 4,4" rotate="20" translate="3,1"/>
<draw fill="red" primitive="rectangle 1,1 4,4" scale="1.5x2"/>
<draw fill="red" primitive="rectangle 1,1 4,4" skewX="70" x="3" affine="2,0,0,2,0,0"/>
<draw/>
<color-floodfill x="3" y="2" fill="red"/>
<color-floodfill geometry="+4+5" fill="blue" fuzz="30000"/>
<color-floodfill x="3" y="2" fuzz="20000"/>
<color-floodfill x="30" y="2" fill="red"/>
<color-floodfill x="3" y="2" bordercolor="black" fuzz="25000" fill="red"/>
<matte-floodfill x="3" y="2" fuzz="30000"/>
<matte-floodfill x="3" y="2" opacity="30000" fuzz="30000"/>
<edge radius="1"/>
<edge/>
<emboss radius="0" sigma="1"/>
<emboss geometry="1"/>
<enhance/>
<equalize/>
<flatten/>
<flip/>
<flop/>
<frame/>
<frame geometry="4x3+1+1" fill="tan"/>
<frame width="5" height="6" outer="2" inner="1"/>
<gamma gamma="1"/>
<gamma/>
<implode amount="0.4"/>
<implode geometry="-0.3"/>
<level/>
<level black="1000" white="50000" gamma="1.3"/>
<median-filter radius="3"/>
<median-filter geometry="3x2"/>
<minify/>
<modulate/>
<modulate brightness="80" saturation="150" hue="70"/>
<modulate factor="90,60"/>
<negate/>
<negate channel="green"/>
<negate gray="true"/>
<normalize/>
<normalize channel="blue"/>
<oil-paint radius="2"/>
<oil-paint geometry="2x1"/>
<opaque fill="red" fuzz="30000"/>
<opaque fill="red" fuzz="30000" channel="red"/>
<quantize colors="5"/>
<quantize colors="6" dither="none" colorspace="gray" treedepth="4"/>
<raise geometry="2"/>
<raise width="3" height="1" raise="true"/>
<raise/>
<reduce-noise radius="3"/>
<reduce-noise geometry="3x3"/>
<repage geometry="30x20+3+4"/>
<repage geometry="+3+4"/>
<repage width="40" x="-2"/><repage geometry="+1-1!"/>
<resample x-resolution="144" y-resolution="36"/>
<resize geometry="50%"/>
<resize width="7" height="20"/>
<resize geometry="20x20" filter="box"/>
<resize geometry="4x4!"/>
<resize/>
<roll geometry="+3+2"/>
<roll x="2" y="-1"/>
<rotate degrees="90"/>
<rotate degrees="25"/>
<rotate geometry="-10"/>
<threshold threshold="30000"/>
<threshold/>
<transparent color="red"/>
<transparent/>
<get width="wide" height="high"/><print output="%[wide]x%[high] %w %m&#10;"/>
<get depth="x"/>
<print output="one&#10;two  "/><print output=" three"/>
<read filename="small.miff"/><append/>
<read filename="small.miff"/><flip/>
<read filename="small.miff"/><negate/>
<read filename="small.miff"/><flatten/>
<read filename="nofile"/><negate/>
<write filename="first.pam"/><flip/>
<write filename="nodir/first.pam"/>
<blur what="x"/>
<what/>
<blur channel="what"/>
<border compose="what"/>
`

// fullScripts are full scripts.
var fullScripts = []string{
	`<image size="8x6" color="red"/>`,
	`<image size="8x6" color="red"><write filename="out.pam"/></image>`,
	`<image size="8x6"><read filename="xc:blue"/><image><read filename="xc:red"/><write filename="out.pam"/></image></image>`,
	`<image background="red" bordercolor="blue" mattecolor="green"><read filename="noise.miff"/><border width="3" height="3"/>
	 <frame geometry="3x3+1+1"/><rotate degrees="20"/><write filename="out.pam"/></image>`,
	`<image gravity="southeast"><read filename="noise.miff"/><crop geometry="5x4+1+2"/><write filename="out.pam"/></image>`,
	`<Image><READ Filename="noise.miff"/><Flip/><write filename="out.pam"/></Image>`,
	`<image color="what"/>`,
	`<image gravity="what"><read filename="noise.miff"/><write filename="out.pam"/></image>`,
	`<print output="1"/>`, ``, `x`, `<image>`, `<image></group>`, `<image/><image/>`, `<!-- x --><msl><image/><image/><msl/></msl>`,
	"<image><blur/><print output=\"1\"/>\n<print output=\"2\"/></image>", "<image><print output=\"1\n2\"/>\n\n</image>",
	"<image><read filename=\"noise.miff\"/><what/><what/>\n<what/></image>",
	`<image><read filename="noise.miff"/><write filename="out.pam"/><flip/><write/></image>`,
	`<image><read filename="noise.miff"/><write filename="out.pam"/><flip/><write quality="9"/></image>`,
	`<image><read filename="noise.miff" quality="3"/><write filename="msl:out"/></image>`,
	`<image><read filename="%[in]"/><resize geometry="%[box]!"/><write filename="%[out]"/><print output="%[filename] %f"/></image>`,
}

// overlays are the attributes of the element <composite>, one in each line. The images "first" and "alpha" are before the image.
const overlays = `
image="first"
image="alpha"
image="alpha" geometry="+3+2"
image="first" x="2" y="-1"
image="alpha" compose="multiply" x="2"
image="first" compose="blend" blend="30"
image="first" compose="blend" opacity="30"
image="first" compose="dissolve" opacity="40"
image="alpha" compose="dissolve" opacity="40"
image="alpha" opacity="20000"
image="first" gravity="center"
image="first" gravity="southeast" geometry="+1+1"
image="alpha" rotate="90"
image="first" rotate="30" color="red"
image="first" tile="true"
image="first" tile="true" compose="plus" x="1"
image="first" channel="red"
image="first" mask="alpha"
image="first" what="1"
image="first" compose="what"
`

// remaps are the attributes of the element <map>.
const remaps = `
image="first"
image="first" dither="true"
image="first" dither="what"
`

// TestConjure compares fullScripts with the C program.
func TestConjure(t *testing.T) {
	program := reftest.Find(t)
	compare := func(script string, options ...string) {
		t.Helper()
		t.Run(script, func(t *testing.T) {
			sameTools(t, program, "conjure", strings.Join(append(options, "msl:script"), " "), func() {
				noise := []string{"-seed", "4", "xc:", "+noise", "random"}
				program.Run(t, nil, append([]string{"-size", "13x11"}, append(noise, "noise.miff")...)...)
				program.Run(t, nil, append([]string{"-size", "5x4"}, append(noise, "small.miff")...)...)
				program.Run(t, nil, append([]string{"-size", "6x5"}, append(noise, "-alpha", "set", "-channel", "A", "+noise", "random", "+channel",
					"alpha.miff")...)...)
				if err := os.WriteFile("script", []byte(script), 0o640); err != nil {
					t.Fatal(err)
				}
			})
		})
	}
	read := func(name string) string { return `<read filename="` + name + `.miff"/>` }
	const write = `<write filename="out.pam"/></image>`
	for line := range strings.Lines(strings.TrimSpace(operations)) {
		compare("<image>" + read("noise") + "\n" + strings.TrimSpace(line) + "\n" + write)
	}
	for _, script := range fullScripts {
		compare(script, "-in", "noise.miff", "-out", "out.pam", "-box", "4x6")
	}
	for element, lines := range map[string]string{"composite": overlays, "map": remaps} {
		for line := range strings.Lines(strings.TrimSpace(lines)) {
			compare(`<group><image id="first">` + read("small") + `</image><image id="alpha">` + read("alpha") + `</image><image id="last">` +
				read("noise") + "\n<" + element + " " + strings.TrimSpace(line) + "/>\n" + write + "</group>")
		}
	}
	sameTools(t, program, "conjure", "nofile\nmsl:nofile\n-size\n-foo x\n-seed x noise.ppm\nnoise.ppm\n-quiet +seed noise.ppm red.ppm", func() {})
}
