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

package main

// vectorLines are command lines for the formats MVG, SVG and INLINE. An argument with spaces has quotation marks.
const vectorLines = `noise.ppm -set mvg:vector-graphics 'viewbox 0 0 30 20 fill red circle 15,10 15,3' out.mvg
noise.ppm -define 'mvg:vector-graphics=push graphic-context fill red circle 15,10 15,3 pop graphic-context' out.svg
noise.ppm -define 'mvg:vector-graphics=push graphic-context fill red translate 3,4 rectangle 5,5 9,9 pop graphic-context' out.svg
noise.ppm -define 'mvg:vector-graphics=viewbox 0 0 30 20 fill red circle 15,10 15,3' -write out.mvg +delete mvg:out.mvg out.ppm
noise.ppm -define 'mvg:vector-graphics=viewbox 0 0 30 20 fill red circle 15,10 15,3' -write out.mvg +delete mvg:out.mvg -verbose info:
noise.ppm -define 'mvg:vector-graphics=viewbox 0 0 30 20 fill red circle 15,10 15,3' -write out.mvg +delete -size 9x40 mvg:out.mvg out.ppm
noise.ppm -define 'mvg:vector-graphics=viewbox 0 0 30 20 fill red circle 15,10 15,3' -write out.mvg +delete -density 144x72 -background blue mvg:out.mvg out.ppm
noise.ppm -define 'mvg:vector-graphics=viewbox 0 0 30 20 fill red circle 15,10 15,3' -write out.mvg +delete -define mvg:max-canvas-area=100 mvg:out.mvg out.ppm
noise.ppm -define 'mvg:vector-graphics=viewbox 0 0 30 20 fill red circle 15,10 15,3' -write out.mvg +delete mvg:out.mvg -trim out.mvg
noise.ppm -define 'mvg:vector-graphics=viewbox 0 0 30 20 fill red circle 15,10 15,3' -write out.mvg +delete mvg:out.mvg +set mvg:vector-graphics out.mvg
noise.ppm -define 'mvg:vector-graphics=viewbox 0 0 30 20 fill red circle 15,10 15,3' -write out.mvg +delete out.mvg out.ppm
noise.ppm -define 'mvg:vector-graphics=image over 1,2 0,0 noise.ppm' -write out.mvg +delete -size 20x20 mvg:out.mvg out.ppm
noise.ppm -define 'mvg:vector-graphics=image over 1,2 0,0 noise.ppm' -write out.mvg +delete -size 20x20 -define mvg:external-references=true mvg:out.mvg out.ppm
noise.ppm -define 'mvg:vector-graphics=image over 1,2 0,0 mvg:out.mvg' -write out.mvg +delete -size 20x20 -define mvg:external-references=true mvg:out.mvg out.ppm
noise.ppm out.mvg
mvg:nothing.mvg info:
noise.ppm -write inline:out.txt +delete inline:out.txt out.ppm
inline:data:image/png;base64,AAAA info:
inline:nothing.txt info:
noise.ppm -draw 'image over 1,2 0,0 data:image/png;base64,AAAA' out.pam`

// init adds the command lines for the drawings.
func init() { lines = append(lines, quoted(vectorLines)...) }
