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

package draw

import (
	"math"
	"slices"

	"github.com/avsuite-go/picturemagic/media/internal/postscript"
)

// operators is a table with operators.
type operators = map[postscript.Name]func(*painter) error

// matrixOf reads a matrix.
func matrixOf(o postscript.Object) (matrix, error) {
	list, err := floats(o)
	if err != nil {
		return identity, err
	}
	if len(list) != len(identity) {
		return identity, postscript.ErrRangeCheck
	}
	return matrix(list), nil
}

// popMatrix takes a matrix from the stack.
func (p *painter) popMatrix() (matrix, error) {
	o, err := p.in.PopObject()
	if err != nil {
		return identity, err
	}
	return matrixOf(o)
}

// popPoint takes a position from the stack.
func (p *painter) popPoint() (q point, err error) { return q, p.in.PopNumbers(&q.x, &q.y) }

// pushPoint puts a position on the stack.
func (p *painter) pushPoint(q point) error {
	if err := p.in.Push(float32(q.x)); err != nil {
		return err
	}
	return p.in.Push(float32(q.y))
}

// writeMatrix writes a matrix to the array at the top of the stack.
func (p *painter) writeMatrix(m matrix) error {
	o, err := p.in.PopObject()
	if err != nil {
		return err
	}
	list, ok := o.Value.(postscript.Array)
	if !ok {
		return postscript.ErrTypeCheck
	}
	if len(list) != len(m) {
		return postscript.ErrRangeCheck
	}
	for i, v := range m {
		list[i] = postscript.Literal(float32(v))
	}
	return p.in.PushObject(o)
}

// ignore makes an operator that only removes its operands.
//
// Parameters:
//   - n: the number of operands.
func ignore(n int) func(*painter) error {
	return func(p *painter) error {
		for range n {
			if _, err := p.in.PopObject(); err != nil {
				return err
			}
		}
		return nil
	}
}

// change makes an operator for a change of the current matrix. If there is a matrix at the top of the stack, the operator writes the result
// to it and does not change the current matrix.
//
// Parameters:
//   - n: the number of operands.
//   - make: returns the matrix for the operands.
func change(n int, make func(v []float64) matrix) func(*painter) error {
	return func(p *painter) error {
		o, err := p.in.PopObject()
		if err != nil {
			return err
		}
		if _, ok := o.Value.(postscript.Array); ok {
			v, err := p.popList(n)
			if err != nil {
				return err
			}
			if err := p.in.PushObject(o); err != nil {
				return err
			}
			return p.writeMatrix(make(v))
		}
		last, ok := o.Number()
		if !ok {
			return postscript.ErrTypeCheck
		}
		v, err := p.popList(n - 1)
		if err != nil {
			return err
		}
		p.matrix = make(append(v, last)).then(p.matrix)
		return nil
	}
}

// transform makes an operator that changes a position with a matrix.
//
// Parameters:
//   - run: changes the position. The result is false if this is not possible.
func transform(run func(m matrix, q point) (point, bool)) func(*painter) error {
	return func(p *painter) error {
		m := p.matrix
		o, err := p.in.PopObject()
		if err != nil {
			return err
		}
		if _, ok := o.Value.(postscript.Array); ok {
			if m, err = matrixOf(o); err != nil {
				return err
			}
		} else if err := p.in.PushObject(o); err != nil {
			return err
		}
		q, err := p.popPoint()
		if err != nil {
			return err
		}
		q, ok := run(m, q)
		if !ok {
			return postscript.ErrUndefinedResult
		}
		return p.pushPoint(q)
	}
}

// setting makes the operators for a number in the graphics state.
//
// Parameters:
//   - field: returns the number.
func setting(field func(s *state) *float64) (set, get func(*painter) error) {
	return func(p *painter) error { return p.in.PopNumbers(field(&p.state)) },
		func(p *painter) error { return p.in.Push(float32(*field(&p.state))) }
}

// choice makes the operators for an integer from 0 to 2 in the graphics state.
//
// Parameters:
//   - field: returns the integer.
func choice(field func(s *state) *int) (set, get func(*painter) error) {
	return func(p *painter) error {
			v, err := p.in.PopNumber()
			if err != nil {
				return err
			}
			if v < 0 || v > 2 {
				return postscript.ErrRangeCheck
			}
			*field(&p.state) = int(v)
			return nil
		},
		func(p *painter) error { return p.in.Push(*field(&p.state)) }
}

// kept makes the operators for a setting that has no effect. The program can read its value.
//
// Parameters:
//   - name: the name of the setting.
//   - usual: its first values.
func kept(name postscript.Name, usual ...postscript.Object) (set, get func(*painter) error) {
	set = func(p *painter) error {
		values := make(postscript.Array, len(usual))
		for i := range slices.Backward(values) {
			var err error
			if values[i], err = p.in.PopObject(); err != nil {
				return err
			}
		}
		other := map[postscript.Name]postscript.Object{name: postscript.Literal(values)}
		for key, value := range p.other {
			if key != name {
				other[key] = value
			}
		}
		p.other = other
		return nil
	}
	get = func(p *painter) error {
		values := usual
		if o, found := p.other[name]; found {
			values = o.Value.(postscript.Array)
		}
		for _, v := range values {
			if err := p.in.PushObject(v); err != nil {
				return err
			}
		}
		return nil
	}
	return set, get
}

// savedState is the result of the operator "gstate". It is the only value of a dictionary, thus a program can only use it as an operand.
type savedState struct{ state }

// stateOperators has the operators for the graphics state and for matrices.
var stateOperators = makeStateOperators()

// makeStateOperators returns the value of [stateOperators].
func makeStateOperators() operators {
	list := operators{
		"gsave":       func(p *painter) error { return p.save(false) },
		"grestore":    func(p *painter) error { p.restore(); return nil },
		"grestoreall": grestoreAll,
		"initgraphics": func(p *painter) error {
			return p.reset()
		},
		"clipsave": func(p *painter) error {
			if len(p.clips) >= maxStack {
				return postscript.ErrLimitCheck
			}
			p.clips = append(slices.Clip(p.clips), p.clip)
			return nil
		},
		"cliprestore": func(p *painter) error {
			if n := len(p.clips) - 1; n >= 0 {
				p.clip, p.clips = p.clips[n], p.clips[:n]
			}
			return nil
		},
		"setdash": func(p *painter) error {
			start, err := p.in.PopNumber()
			if err != nil {
				return err
			}
			o, err := p.in.PopObject()
			if err != nil {
				return err
			}
			list, err := floats(o)
			if err != nil {
				return err
			}
			if len(list) > 100 || slices.ContainsFunc(list, func(v float64) bool { return v < 0 }) {
				return postscript.ErrRangeCheck
			}
			p.dash, p.dashStart = list, start
			return nil
		},
		"currentdash": func(p *painter) error {
			if err := p.in.PushObject(numberList(p.dash...)); err != nil {
				return err
			}
			return p.in.Push(float32(p.dashStart))
		},
		"gstate": func(p *painter) error {
			d := postscript.NewDict(1)
			d.Put("state", postscript.Literal(&savedState{p.state}))
			return p.in.Push(d)
		},
		"currentgstate": func(p *painter) error {
			d, err := postscript.Pop[*postscript.Dict](p.in)
			if err != nil {
				return err
			}
			p.path.segments = slices.Clip(p.path.segments)
			d.Put("state", postscript.Literal(&savedState{p.state}))
			return p.in.Push(d)
		},
		"setgstate": func(p *painter) error {
			d, err := postscript.Pop[*postscript.Dict](p.in)
			if err != nil {
				return err
			}
			o, _ := d.Get("state")
			s, ok := o.Value.(*savedState)
			if !ok {
				return postscript.ErrTypeCheck
			}
			p.state = s.state
			p.path.segments = slices.Clip(p.path.segments)
			return nil
		},
		"matrix":        func(p *painter) error { return p.in.PushObject(numberList(identity[:]...)) },
		"identmatrix":   func(p *painter) error { return p.writeMatrix(identity) },
		"defaultmatrix": func(p *painter) error { return p.writeMatrix(identity) },
		"currentmatrix": func(p *painter) error { return p.writeMatrix(p.matrix) },
		"initmatrix":    func(p *painter) error { p.matrix = identity; return nil },
		"setmatrix": func(p *painter) error {
			m, err := p.popMatrix()
			if err == nil {
				p.matrix = m
			}
			return err
		},
		"concat": func(p *painter) error {
			m, err := p.popMatrix()
			if err == nil {
				p.matrix = m.then(p.matrix)
			}
			return err
		},
		"concatmatrix": func(p *painter) error {
			result, err := p.in.PopObject()
			if err != nil {
				return err
			}
			second, err := p.popMatrix()
			if err != nil {
				return err
			}
			first, err := p.popMatrix()
			if err != nil {
				return err
			}
			if err := p.in.PushObject(result); err != nil {
				return err
			}
			return p.writeMatrix(first.then(second))
		},
		"invertmatrix": func(p *painter) error {
			result, err := p.in.PopObject()
			if err != nil {
				return err
			}
			m, err := p.popMatrix()
			if err != nil {
				return err
			}
			inverse, ok := m.invert()
			if !ok {
				return postscript.ErrUndefinedResult
			}
			if err := p.in.PushObject(result); err != nil {
				return err
			}
			return p.writeMatrix(inverse)
		},
		"translate": change(2, func(v []float64) matrix { return matrix{1, 0, 0, 1, v[0], v[1]} }),
		"scale":     change(2, func(v []float64) matrix { return matrix{v[0], 0, 0, v[1], 0, 0} }),
		"rotate": change(1, func(v []float64) matrix {
			s, c := math.Sincos(math.Remainder(v[0], 360) * math.Pi / 180)
			if math.Mod(v[0], 90) == 0 { // The result must be exact for these angles.
				s, c = math.Round(s), math.Round(c)
			}
			return matrix{c, s, -s, c, 0, 0}
		}),
		"transform":  transform(func(m matrix, q point) (point, bool) { return m.apply(q), true }),
		"dtransform": transform(func(m matrix, q point) (point, bool) { return m.distance(q), true }),
		"itransform": transform(func(m matrix, q point) (point, bool) {
			inverse, ok := m.invert()
			return inverse.apply(q), ok
		}),
		"idtransform": transform(func(m matrix, q point) (point, bool) {
			inverse, ok := m.invert()
			return inverse.distance(q), ok
		}),
	}
	list["setlinewidth"], list["currentlinewidth"] = setting(func(s *state) *float64 { return &s.width })
	list["setmiterlimit"], list["currentmiterlimit"] = setting(func(s *state) *float64 { return &s.miter })
	list["setlinecap"], list["currentlinecap"] = choice(func(s *state) *int { return &s.cap })
	list["setlinejoin"], list["currentlinejoin"] = choice(func(s *state) *int { return &s.join })
	zero, one, off := postscript.Literal(0), postscript.Literal(1), postscript.Literal(false)
	empty := postscript.Object{Value: postscript.Array{}, Executable: true}
	for name, usual := range map[postscript.Name][]postscript.Object{"flat": {one}, "smoothness": {zero}, "strokeadjust": {off},
		"overprint": {off}, "transfer": {empty}, "colortransfer": {empty, empty, empty, empty}, "blackgeneration": {empty},
		"undercolorremoval": {empty}, "screen": {postscript.Literal(60), zero, empty},
		"colorscreen": {postscript.Literal(60), zero, empty, postscript.Literal(60), zero, empty, postscript.Literal(60), zero, empty,
			postscript.Literal(60), zero, empty}, "colorrendering": {postscript.Literal(postscript.NewDict(0))},
		"halftone": {postscript.Literal(postscript.NewDict(0))}} {
		list["set"+name], list["current"+name] = kept(name, usual...)
	}
	return list
}

// grestoreAll is the operator "grestoreall".
func grestoreAll(p *painter) error {
	for len(p.stack) > 0 {
		all := p.stack[len(p.stack)-1].all
		p.restore()
		if all {
			break
		}
	}
	return nil
}

// drawing makes an operator that adds something to the path.
//
// Parameters:
//   - n: the number of points in the operands.
//   - relative: the points are distances from the current point.
//   - needs: the operator needs a current point.
//   - run: does the work. The points are positions on the page.
func drawing(n int, relative, needs bool, run func(p *path, q []point)) func(*painter) error {
	return func(p *painter) error {
		v, err := p.popList(2 * n)
		if err != nil {
			return err
		}
		if needs && !p.path.open {
			return postscript.ErrNoCurrentPoint
		}
		points := make([]point, n)
		for i := range points {
			q := point{v[2*i], v[2*i+1]}
			if relative {
				d := p.matrix.distance(q)
				points[i] = point{p.path.current.x + d.x, p.path.current.y + d.y}
			} else {
				points[i] = p.matrix.apply(q)
			}
		}
		if err := p.in.Use(100); err != nil {
			return err
		}
		run(&p.path, points)
		return nil
	}
}

// arcOperator makes the operators "arc" and "arcn".
//
// Parameters:
//   - clockwise: the direction.
func arcOperator(clockwise bool) func(*painter) error {
	return func(p *painter) error {
		v, err := p.popList(5)
		if err != nil {
			return err
		}
		if err := p.in.Use(500); err != nil {
			return err
		}
		from, to := v[3], v[4]
		if math.IsNaN(from+to) || math.IsInf(from+to, 0) {
			return postscript.ErrRangeCheck
		}
		if clockwise {
			if to > from {
				to -= 360 * math.Ceil((to-from)/360)
			}
			to = max(to, from-360*2) // More turns make the same circle.
		} else {
			if to < from {
				to += 360 * math.Ceil((from-to)/360)
			}
			to = min(to, from+360*2)
		}
		p.path.arc(p.matrix, point{v[0], v[1]}, v[2], from, to)
		return nil
	}
}

// tangentArc adds an arc between two lines that have a common point.
//
// Parameters:
//   - v: the common point, the end of the second line, and the radius.
//
// It returns the two points at which the arc touches the lines.
func (p *painter) tangentArc(v []float64) (first, second point, err error) {
	inverse, ok := p.matrix.invert()
	if !p.path.open {
		return first, second, postscript.ErrNoCurrentPoint
	}
	if !ok {
		return first, second, postscript.ErrUndefinedResult
	}
	start, corner, end, radius := inverse.apply(p.path.current), point{v[0], v[1]}, point{v[2], v[3]}, v[4]
	if start == corner || corner == end {
		p.path.line(p.matrix.apply(corner))
		return corner, corner, nil
	}
	a, b := direction(corner, start, 1), direction(corner, end, 1)
	cross, dot := a.x*b.y-a.y*b.x, a.x*b.x+a.y*b.y
	if math.Abs(cross) < 1e-9 || radius == 0 { // The lines have the same direction.
		p.path.line(p.matrix.apply(corner))
		return corner, corner, nil
	}
	reach := radius * (1 + dot) / math.Abs(cross) // This is the radius divided by the tangent of half of the angle.
	first = point{corner.x + a.x*reach, corner.y + a.y*reach}
	second = point{corner.x + b.x*reach, corner.y + b.y*reach}
	middle := direction(point{}, point{a.x + b.x, a.y + b.y}, math.Hypot(reach, radius))
	center := point{corner.x + middle.x, corner.y + middle.y}
	angle := func(q point) float64 { return math.Atan2(q.y-center.y, q.x-center.x) * 180 / math.Pi }
	from := angle(first)
	p.path.arc(p.matrix, center, radius, from, from+math.Remainder(angle(second)-from, 360))
	return first, second, nil
}

// popRectangles takes one rectangle or an array with rectangles from the stack.
func (p *painter) popRectangles() (*path, error) {
	o, err := p.in.PopObject()
	if err != nil {
		return nil, err
	}
	var list []float64
	if v, ok := o.Number(); ok {
		if list, err = p.popList(3); err != nil {
			return nil, err
		}
		list = append(list, v)
	} else if list, err = numberArray(o); err != nil {
		return nil, err
	}
	area := &path{}
	for r := range slices.Chunk(list, 4) {
		if len(r) < 4 {
			return nil, postscript.ErrRangeCheck
		}
		area.rectangle(p.matrix, r[0], r[1], r[2], r[3])
	}
	return area, p.in.Use(len(list) * 100)
}

// pathOperators has the operators that make and examine paths.
var pathOperators = operators{
	"newpath":   func(p *painter) error { p.path = path{}; return nil },
	"moveto":    drawing(1, false, false, func(p *path, q []point) { p.move(q[0]) }),
	"rmoveto":   drawing(1, true, true, func(p *path, q []point) { p.move(q[0]) }),
	"lineto":    drawing(1, false, true, func(p *path, q []point) { p.line(q[0]) }),
	"rlineto":   drawing(1, true, true, func(p *path, q []point) { p.line(q[0]) }),
	"curveto":   drawing(3, false, true, func(p *path, q []point) { p.curve(q[0], q[1], q[2]) }),
	"rcurveto":  drawing(3, true, true, func(p *path, q []point) { p.curve(q[0], q[1], q[2]) }),
	"closepath": func(p *painter) error { p.path.closeLine(); return nil },
	"arc":       arcOperator(false),
	"arcn":      arcOperator(true),
	"arct": func(p *painter) error {
		v, err := p.popList(5)
		if err != nil {
			return err
		}
		_, _, err = p.tangentArc(v)
		return err
	},
	"arcto": func(p *painter) error {
		v, err := p.popList(5)
		if err != nil {
			return err
		}
		first, second, err := p.tangentArc(v)
		if err != nil {
			return err
		}
		if err := p.pushPoint(first); err != nil {
			return err
		}
		return p.pushPoint(second)
	},
	"currentpoint": func(p *painter) error {
		if !p.path.open {
			return postscript.ErrNoCurrentPoint
		}
		inverse, ok := p.matrix.invert()
		if !ok {
			return postscript.ErrUndefinedResult
		}
		return p.pushPoint(inverse.apply(p.path.current))
	},
	"pathbbox": func(p *painter) error {
		if !p.path.open {
			return postscript.ErrNoCurrentPoint
		}
		inverse, ok := p.matrix.invert()
		if !ok {
			return postscript.ErrUndefinedResult
		}
		low, high := p.path.box(inverse)
		if err := p.pushPoint(low); err != nil {
			return err
		}
		return p.pushPoint(high)
	},
	"flattenpath": func(p *painter) error { return p.replacePath(p.path.flat(0.05)) },
	"reversepath": func(p *painter) error { return p.replacePath(p.path.reversed()) },
	"strokepath":  func(p *painter) error { return p.replacePath(p.path.outline(p.matrix, &p.state)) },
	"clippath": func(p *painter) error {
		if p.clip != nil {
			return p.replacePath(&path{segments: slices.Clone(p.clip.path.segments), start: p.clip.path.start,
				current: p.clip.path.current, open: p.clip.path.open})
		}
		p.path = path{}
		p.path.rectangle(identity, p.box[0], p.box[1], p.box[2]-p.box[0], p.box[3]-p.box[1])
		return nil
	},
	"initclip": func(p *painter) error { p.clip = nil; return nil },
	"clip":     func(p *painter) error { return p.clipTo(p.path, false) },
	"eoclip":   func(p *painter) error { return p.clipTo(p.path, true) },
	"rectclip": func(p *painter) error {
		area, err := p.popRectangles()
		if err != nil {
			return err
		}
		p.path = path{}
		return p.clipTo(*area, false)
	},
	"pathforall": pathForAll,
	"setbbox":    ignore(4),
	"ucache":     ignore(0),
	"ustrokepath": func(p *painter) error {
		m, err := p.popOptionalMatrix()
		if err != nil {
			return err
		}
		if err := p.userPath(func() error { return p.replacePath(p.path.outline(m.then(p.matrix), &p.state)) }, true); err != nil {
			return err
		}
		return nil
	},
	"uappend": func(p *painter) error { return p.userPath(func() error { return nil }, true) },
	"upath": func(p *painter) error {
		if _, err := postscript.Pop[bool](p.in); err != nil {
			return err
		}
		inverse, ok := p.matrix.invert()
		if !ok {
			return postscript.ErrUndefinedResult
		}
		low, high := p.path.box(inverse)
		program := userPathProgram(low, high)
		for _, s := range p.path.segments {
			for _, q := range s.ends() {
				q = inverse.apply(q)
				program = append(program, postscript.Literal(float32(q.x)), postscript.Literal(float32(q.y)))
			}
			name := map[byte]postscript.Name{'m': "moveto", 'l': "lineto", 'c': "curveto", 'h': "closepath"}[s.kind]
			program = append(program, postscript.Object{Value: name, Executable: true})
		}
		if err := p.in.Use(len(program) * 30); err != nil {
			return err
		}
		return p.in.PushObject(postscript.Object{Value: program, Executable: true})
	},
}

// userPathProgram returns the start of the procedure for a path, which gives its box.
func userPathProgram(low, high point) postscript.Array {
	list := numberList(low.x, low.y, high.x, high.y).Value.(postscript.Array)
	return append(list, postscript.Object{Value: postscript.Name("setbbox"), Executable: true})
}

// replacePath makes a path the current one.
func (p *painter) replacePath(area *path) error {
	p.path = *area
	return p.in.Use(100 * len(area.segments))
}

// clipTo makes an area a new limit of the painted area.
//
// Parameters:
//   - area: the area.
//   - evenOdd: refer to [painter.fill].
func (p *painter) clipTo(area path, evenOdd bool) error {
	if p.clip != nil && p.clip.depth >= maxClips {
		return postscript.ErrLimitCheck
	}
	p.limitTo(area, evenOdd)
	return p.in.Use(100)
}

// pathForAll is the operator "pathforall". It calls a procedure for each part of the path.
func pathForAll(p *painter) error {
	var procedures [4]postscript.Object
	for i := range slices.Backward(procedures[:]) {
		var err error
		if procedures[i], err = p.in.PopProcedure(); err != nil {
			return err
		}
	}
	inverse, ok := p.matrix.invert()
	if !ok {
		return postscript.ErrUndefinedResult
	}
	for _, s := range slices.Clone(p.path.segments) {
		for _, q := range s.ends() {
			if err := p.pushPoint(inverse.apply(q)); err != nil {
				return err
			}
		}
		if err := p.in.Call(procedures[map[byte]int{'m': 0, 'l': 1, 'c': 2, 'h': 3}[s.kind]]); err != nil {
			return postscript.LoopEnd(err)
		}
	}
	return nil
}

// popOptionalMatrix takes a matrix from the stack, if there is one at its top.
func (p *painter) popOptionalMatrix() (matrix, error) {
	o, err := p.in.PopObject()
	if err != nil {
		return identity, err
	}
	if list, ok := o.Value.(postscript.Array); ok && len(list) == len(identity) && !o.Executable {
		if m, err := matrixOf(o); err == nil {
			return m, nil
		}
	}
	return identity, p.in.PushObject(o)
}

// userPathCodes has the operators for the numbers in a user path.
var userPathCodes = [...]struct {
	name     postscript.Name
	operands int
}{{"setbbox", 4}, {"moveto", 2}, {"rmoveto", 2}, {"lineto", 2}, {"rlineto", 2}, {"curveto", 6}, {"rcurveto", 6}, {"arc", 5}, {"arcn", 5},
	{"arct", 5}, {"closepath", 0}, {"ucache", 0}}

// userPath takes a path from the stack, which is a procedure or an array with numbers and codes, and uses it.
//
// Parameters:
//   - run: uses the path while it is the current one.
//   - keep: the path stays the current one, and does not replace the one before it.
func (p *painter) userPath(run func() error, keep bool) error {
	o, err := p.in.PopObject()
	if err != nil {
		return err
	}
	list, ok := o.Value.(postscript.Array)
	if !ok {
		return postscript.ErrTypeCheck
	}
	before := p.path
	if !keep {
		p.path = path{}
		defer func() { p.path = before }()
	}
	codes, isText := postscript.String(nil), false
	if len(list) == 2 && !o.Executable {
		codes, isText = list[1].Value.(postscript.String)
	}
	if !isText {
		if err := p.in.Call(postscript.Object{Value: list, Executable: true}); err != nil {
			return err
		}
		return run()
	}
	numbers, err := numberArray(list[0])
	if err != nil {
		return err
	}
	repeat := 1
	for _, c := range codes {
		if c > 32 { // The code is the number of repetitions of the next one.
			repeat = int(c) - 32
			continue
		}
		if int(c) >= len(userPathCodes) {
			return postscript.ErrRangeCheck
		}
		code := userPathCodes[c]
		for range repeat {
			if len(numbers) < code.operands {
				return postscript.ErrRangeCheck
			}
			for _, v := range numbers[:code.operands] {
				if err := p.in.Push(float32(v)); err != nil {
					return err
				}
			}
			numbers = numbers[code.operands:]
			if err := p.operator(code.name); err != nil {
				return err
			}
		}
		repeat = 1
	}
	return run()
}

// paintOperators has the operators that paint.
var paintOperators = operators{
	"fill":   func(p *painter) error { return p.paintPath(func() error { return p.fill(&p.path, false) }) },
	"eofill": func(p *painter) error { return p.paintPath(func() error { return p.fill(&p.path, true) }) },
	"stroke": func(p *painter) error { return p.paintPath(func() error { return p.stroke(&p.path, p.matrix) }) },
	"ufill": func(p *painter) error {
		return p.userPath(func() error { return p.fill(&p.path, false) }, false)
	},
	"ueofill": func(p *painter) error { return p.userPath(func() error { return p.fill(&p.path, true) }, false) },
	"ustroke": func(p *painter) error {
		m, err := p.popOptionalMatrix()
		if err != nil {
			return err
		}
		return p.userPath(func() error { return p.stroke(&p.path, m.then(p.matrix)) }, false)
	},
	"rectfill": func(p *painter) error {
		area, err := p.popRectangles()
		if err != nil {
			return err
		}
		return p.fill(area, false)
	},
	"rectstroke": func(p *painter) error {
		m, err := p.popOptionalMatrix()
		if err != nil {
			return err
		}
		area, err := p.popRectangles()
		if err != nil {
			return err
		}
		return p.stroke(area, m.then(p.matrix))
	},
	"image":       image,
	"imagemask":   imageMask,
	"colorimage":  colorImage,
	"shfill":      fillShading,
	"makepattern": makePattern,
	"execform":    executeForm,
}

// paintPath paints the current path and then removes it.
func (p *painter) paintPath(paint func() error) error {
	err := paint()
	p.path = path{}
	return err
}

// executeForm is the operator "execform". It draws a picture that a dictionary describes.
func executeForm(p *painter) error {
	d, err := postscript.Pop[*postscript.Dict](p.in)
	if err != nil {
		return err
	}
	if p.depth >= maxDepth {
		return postscript.ErrLimitCheck
	}
	list, err := numbersOf(d, "Matrix", 6)
	if err != nil {
		return err
	}
	box, err := numbersOf(d, "BBox", 4)
	if err != nil {
		return err
	}
	procedure, _ := d.Get("PaintProc")
	if err := p.save(false); err != nil {
		return err
	}
	n := len(p.stack)
	p.depth++
	defer func() {
		p.depth--
		if len(p.stack) >= n {
			p.stack = p.stack[:n]
			p.restore()
		}
	}()
	p.matrix = matrix(list).then(p.matrix)
	area := path{}
	area.rectangle(p.matrix, box[0], box[1], box[2]-box[0], box[3]-box[1])
	if err := p.clipTo(area, false); err != nil {
		return err
	}
	p.path = path{}
	if err := p.in.Push(d); err != nil {
		return err
	}
	return p.in.Call(procedure)
}

// colorOperators has the operators for colors.
var colorOperators = operators{
	"setgray":      deviceColor(1),
	"setrgbcolor":  deviceColor(3),
	"setcmykcolor": deviceColor(4),
	"sethsbcolor": func(p *painter) error {
		v, err := p.popList(3)
		if err != nil {
			return err
		}
		return p.setDevice(fromHSB(clampAll(v))...)
	},
	"currentgray":      currentColor(color.gray),
	"currentrgbcolor":  currentColor(color.rgb),
	"currentcmykcolor": currentColor(color.cmyk),
	"currenthsbcolor":  currentColor(func(c color) color { return toHSB(c.rgb()) }),
	"setcolorspace": func(p *painter) error {
		o, err := p.in.PopObject()
		if err != nil {
			return err
		}
		s, err := p.parseSpace(o, 0)
		if err != nil {
			return err
		}
		if _, ok := o.Value.(postscript.Array); !ok {
			o = postscript.Literal(postscript.Array{o})
		}
		return p.setSpace(s, o)
	},
	"currentcolorspace": func(p *painter) error { return p.in.PushObject(p.paint.object) },
	"setcolor": func(p *painter) error {
		o, err := p.in.PopObject()
		if err != nil {
			return err
		}
		n := p.paint.space.inks()
		if d, ok := o.Value.(*postscript.Dict); ok {
			if made := p.patterns[d]; made != nil && made.colored {
				n = 0
			}
			inks, err := p.popList(n)
			if err != nil {
				return err
			}
			return p.setPattern(d, inks)
		}
		if err := p.in.PushObject(o); err != nil {
			return err
		}
		if _, ok := p.paint.space.(patternSpace); ok {
			return postscript.ErrTypeCheck
		}
		inks, err := p.popList(n)
		if err != nil {
			return err
		}
		return p.setColor(inks)
	},
	"currentcolor": func(p *painter) error {
		for _, v := range p.paint.inks {
			if err := p.in.Push(float32(v)); err != nil {
				return err
			}
		}
		if p.paint.source != nil {
			return p.in.Push(p.paint.source)
		}
		return nil
	},
	"setpattern": func(p *painter) error {
		d, err := postscript.Pop[*postscript.Dict](p.in)
		if err != nil {
			return err
		}
		made := p.patterns[d]
		if made == nil {
			return postscript.ErrTypeCheck
		}
		var inks []float64
		base, isPattern := p.paint.space.(patternSpace)
		if !made.colored {
			n := p.paint.space.inks()
			if isPattern && base.space == nil {
				return postscript.ErrRangeCheck
			}
			if inks, err = p.popList(n); err != nil {
				return err
			}
		}
		if !isPattern {
			s := patternSpace{p.paint.space}
			name := postscript.Literal(postscript.Name("Pattern"))
			if err := p.setSpace(s, postscript.Literal(postscript.Array{name, p.paint.object})); err != nil {
				return err
			}
		}
		return p.setPattern(d, inks)
	},
}

// deviceColor makes an operator that selects a color, such as "setgray".
//
// Parameters:
//   - n: the number of components.
func deviceColor(n int) func(*painter) error {
	return func(p *painter) error {
		v, err := p.popList(n)
		if err != nil {
			return err
		}
		return p.setDevice(v...)
	}
}

// currentColor makes an operator that gives the current color to the program.
//
// Parameters:
//   - convert: changes the color to the color space of the operator.
func currentColor(convert func(color) color) func(*painter) error {
	return func(p *painter) error {
		for _, v := range convert(p.paint.color) {
			if err := p.in.Push(float32(v)); err != nil {
				return err
			}
		}
		return nil
	}
}

// fromHSB returns the red, green and blue components for a hue, a saturation and a brightness.
func fromHSB(c color) color {
	sector := math.Floor(c[0] * 6)
	part := c[0]*6 - sector
	v := c[2]
	low, falling, rising := v*(1-c[1]), v*(1-c[1]*part), v*(1-c[1]*(1-part))
	switch int(sector) % 6 {
	case 0:
		return color{v, rising, low}
	case 1:
		return color{falling, v, low}
	case 2:
		return color{low, v, rising}
	case 3:
		return color{low, falling, v}
	case 4:
		return color{rising, low, v}
	}
	return color{v, low, falling}
}

// toHSB returns the hue, the saturation and the brightness for a color with red, green and blue.
func toHSB(c color) color {
	high, low := max(c[0], c[1], c[2]), min(c[0], c[1], c[2])
	d := high - low
	if d == 0 {
		return color{0, 0, high}
	}
	hue := 0.0
	switch high {
	case c[0]:
		hue = (c[1] - c[2]) / d
	case c[1]:
		hue = 2 + (c[2]-c[0])/d
	default:
		hue = 4 + (c[0]-c[1])/d
	}
	return color{math.Mod(hue/6+1, 1), d / high, high}
}

// pageOperators has the operators for pages.
var pageOperators = operators{
	"showpage": func(p *painter) error { return p.showPage(false) },
	"copypage": func(p *painter) error { return p.showPage(true) },
	"erasepage": func(p *painter) error {
		if p.depth == 0 {
			p.canvas = newCanvas()
		}
		return nil
	},
	// ImageMagick also ignores the settings of the page, because the size comes from the comments of the program.
	"setpagedevice": ignore(1),
	"currentpagedevice": func(p *painter) error {
		d := postscript.NewDict(4)
		d.Put("PageSize", numberList(p.box[2], p.box[3]))
		d.Put("HWResolution", numberList(72, 72))
		return p.in.Push(d)
	},
	"nulldevice": func(p *painter) error { p.null = true; return nil },
}
