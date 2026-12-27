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
// language governing permissions and limitations under the License.

// Changed: ported to Go from MagickCore/fx.c in ImageMagick 7.1.2-39.

package fx

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/avsuite-go/picturemagic/colors"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
	"github.com/avsuite-go/picturemagic/transform"
)

const (
	nowhere     = -2  // An address that is not known.
	longestWord = 100 // The largest number of characters in a name.
	deepest     = 600 // The largest number of expressions in expressions.
)

// ErrEmpty tells that a part of the text has no expression. The C program does not show a message then, and does not change the image.
var ErrEmpty = errors.New("the expression is empty")

// compiler changes the text of an expression into a [Program]. It uses the algorithm with two stacks: the operators wait on a stack
// until their operands are in the program.
//
// The methods stop with a panic of the type failure if the text is not correct. The methods with a result ok return false if there is
// no expression. For some functions, this is not an error.
type compiler struct {
	*Program
	text      string
	at        int    // The position in the text.
	word      string // The name at the position.
	stack     []operator
	depth     int // The number of expressions that are not complete.
	variables []string
}

// failure is the value of a panic for a text that is not correct.
type failure struct{ error }

// Compile changes an expression into a program.
//
// Parameters:
//   - text: the expression, for example "u.r > 0.5 ? 1 : v".
//   - o: the images and the settings.
func Compile(text string, o Options) (p *Program, err error) {
	c := &compiler{Program: &Program{o: o}, text: text}
	defer func() {
		switch problem := recover().(type) {
		case nil:
		case failure:
			p, err = nil, problem.error
		default:
			panic(problem)
		}
	}()
	for _, m := range o.Images {
		view, err := transform.NewView(m.Image, m.Virtual)
		if err != nil {
			return nil, err
		}
		c.views = append(c.views, view)
		c.statistics = append(c.statistics, sync.OnceValue(func() *statistics.Statistics {
			s := statistics.Of(m.Image, 0)
			if !m.Channels.All() {
				s.Overall = statistics.Of(m.Image, m.Channels).Overall
			}
			return &s
		}))
	}
	limit, ok := c.list(";")
	if !ok {
		return nil, ErrEmpty
	}
	if c.depth != 0 || limit != 0 && limit != ';' {
		return nil, fmt.Errorf("the expression is not complete at '%s'", c.rest())
	}
	c.Program.variables = len(c.variables)
	c.inOrder = c.inOrder || c.remembers()
	return c.Program, nil
}

// remembers tells if a variable can have a value from the pixel before. This occurs if the first change of a variable is in a part of
// the program that a jump can go around.
func (c *compiler) remembers() bool {
	changed, conditional := make([]bool, len(c.variables)), 0
	for at, i := range c.code {
		switch i.kind {
		case jump, jumpZero:
			conditional = max(conditional, i.target)
		case store:
			if !changed[i.target] && at < conditional {
				return true
			}
			changed[i.target] = true
		}
	}
	return false
}

// fail stops the compiler.
func (c *compiler) fail(format string, args ...any) {
	panic(failure{fmt.Errorf(format+" at '%s'", append(args, c.rest())...)})
}

// rest returns the first characters of the text after the position, for a message.
func (c *compiler) rest() string { return short(c.text[c.at:]) }

// short returns the start of a text for a message.
func short(text string) string {
	if len(text) > 20 {
		text = text[:20] + "..."
	}
	if end := strings.IndexAny(text, "\r\n"); end >= 0 {
		text = text[:end] + "..."
	}
	return text
}

// next goes to the next character that is not a space, and returns it. At the end of the text, the result is 0.
func (c *compiler) next() byte {
	for c.at < len(c.text) && strings.IndexByte(" \t\n\v\f\r", c.text[c.at]) >= 0 {
		c.at++
	}
	return c.here()
}

// here returns the character at the position. At the end of the text, the result is 0.
func (c *compiler) here() byte {
	if c.at < len(c.text) {
		return c.text[c.at]
	}
	return 0
}

// skip goes to the character after the next one if the next character is the correct one.
func (c *compiler) skip(character byte) bool {
	if c.next() != character {
		return false
	}
	c.at++
	return true
}

// expect is the same as skip, but it stops the compiler if the character is not there.
func (c *compiler) expect(character byte) {
	if !c.skip(character) {
		c.fail("expected character '%c'", character)
	}
}

// ends tells if a character is one of the limits of an expression, or the end of the text.
func ends(limits string, character byte) bool {
	return character == 0 || strings.IndexByte(limits, character) >= 0
}

// letters returns the number of characters at the start of a text that are in a range.
func letters(text string, first, last byte) int {
	n := 0
	for n < len(text) && text[n] >= first && text[n] <= last {
		n++
	}
	return n
}

// words returns the number of letters at the start of a text.
func words(text string) int {
	n := 0
	for n < len(text) && text[n]|0x20 >= 'a' && text[n]|0x20 <= 'z' {
		n++
	}
	return n
}

// read finds the name at the position, but does not go to its end. The name can have digits at the end, such as "gray47", and one
// character "_". If there is no name, c.word is empty.
func (c *compiler) read() {
	text := c.text[c.at:]
	n := words(text)
	if n > 0 {
		for _, prefix := range []string{"icc-", "device-"} {
			if len(text) >= len(prefix) && strings.EqualFold(text[:len(prefix)], prefix) {
				c.word = text[:len(prefix)+words(text[len(prefix):])]
				return
			}
		}
		if n < len(text) && text[n] == '_' {
			n++
		}
		n += words(text[n:])
		n += letters(text[n:], '0', '9')
	}
	if n >= longestWord {
		c.fail("the name is too long")
	}
	c.word = text[:n]
}

// pass goes to the end of the name.
func (c *compiler) pass() { c.at += len(c.word) }

// emit adds an instruction to the program and returns it.
func (c *compiler) emit(i instruction) *instruction {
	if i.channel == 0 && i.kind != perform {
		i.channel = noChannel
	}
	c.code = append(c.code, i)
	return c.last()
}

// last returns the last instruction of the program.
func (c *compiler) last() *instruction { return &c.code[len(c.code)-1] }

// goTo adds a jump and returns its position. If the target is not known, set it later.
func (c *compiler) goTo(kind kind, target int) int {
	i := instruction{kind: kind, target: target, silent: true}
	if kind == jumpZero {
		i.arguments = 1
	}
	c.emit(i)
	return len(c.code) - 1
}

// number adds a number to the program.
func (c *compiler) number(v float64) { c.emit(instruction{kind: constant, value: v}) }

// list compiles expressions with the character ";" between them.
//
// Parameters:
//   - limits: the characters after the last expression.
//
// The result limit is the character after the last expression, or 0 at the end of the text.
func (c *compiler) list(limits string) (limit byte, ok bool) {
	if c.next() == 0 {
		return 0, false
	}
	if strings.IndexByte(limits, ';') < 0 {
		limits += ";"
	}
	for {
		if c.next() == 0 {
			return limit, false
		}
		clear := false
		if limit, ok = c.expression(limits, &clear); !ok {
			return limit, false
		}
		if len(c.code) > 0 && limit == ';' {
			c.last().silent = true
		}
		if c.here() == 0 || limit != ';' {
			return limit, true
		}
	}
}

// operand is the result of [compiler.operand].
type operand struct {
	variable int  // The number of the variable, or nowhere if the operand is not a variable or is already in the program.
	named    bool // The operand is a variable.
	fresh    bool // The variable has no value until now.
}

// expression compiles one expression.
//
// Parameters:
//   - limits: refer to [compiler.list].
//   - clears: the function sets it to true if the expression can go around a part of the program. The stack must then become empty
//     after the outer expression.
func (c *compiler) expression(limits string, clears *bool) (limit byte, ok bool) {
	if c.depth >= deepest {
		c.fail("the expression has too many levels")
	}
	c.depth++
	first := c.next()
	if ends(limits, first) {
		if first != 0 {
			c.at++
		}
		c.depth--
		return first, false
	}
	if strings.IndexByte("-+~!", first) >= 0 && strings.TrimSpace(c.text[c.at+1:]) == "" {
		c.at = len(c.text)
		return 0, false // The C program does not show a message here.
	}
	var last operator
	question, separator := nowhere, nowhere // The positions of the jumps for "?" and ":".
	started := false                        // There was an operator.
	left := c.operand(clears)
	target := left.variable
	for !ends(limits, c.next()) {
		last, started = c.operator(), true
		c.next()
		changes, counts := last.changes(), last == increment || last == decrement
		switch {
		case left.fresh && last != assign:
			c.fail("expected assignment after the new variable '%s'", c.word)
		case !left.named && (last == assign || changes):
			c.fail("attempted assignment to '%s', which is not a variable", c.word)
		}
		if left.named && (last == assign || changes) && !counts {
			if limit, ok = c.expression(limits, clears); !ok {
				return limit, false
			}
			if c.here() == 0 || ends(limits, limit) {
				break
			}
		}
		if left.named && last != assign && !changes && target != nowhere {
			c.emit(instruction{kind: load, target: target})
			target = nowhere
		}
		if left.named {
			for len(c.stack) > 0 && c.stack[len(c.stack)-1].prefix() {
				c.pop()
			}
		}
		c.conditional(&question, &separator)
		if separator != nowhere {
			if limit, ok = c.expression(",);", clears); !ok {
				return limit, false
			}
			left = operand{variable: nowhere}
			break
		}
		left = operand{variable: nowhere}
		if ends(limits, c.here()) {
			if counts {
				break
			}
			c.fail("expected operand after operator")
		}
		if counts {
			c.fail("'++' and '--' must be the final operators in an expression")
		}
		left = c.operand(clears)
		c.next()
		if left.fresh && last != assign {
			c.fail("new variable '%s' after an operator that is not an assignment", c.word)
		}
		if left.named && !left.fresh {
			c.emit(instruction{kind: load, target: left.variable})
			left.variable = nowhere
		}
		target = left.variable
	}
	assigns, changes := started && last == assign, started && last.changes()
	if left.named && !assigns && !changes && target != nowhere {
		if left.fresh {
			c.fail("new variable '%s' needs an assignment", c.word)
		}
		c.emit(instruction{kind: load, target: target})
	}
	if here := c.here(); here != 0 && limit == 0 && ends(limits, here) {
		limit = here
		c.at++
	}
	c.finish(target, assigns, changes)
	if question != nowhere {
		if separator == nowhere {
			c.fail("'?' without ':'")
		}
		*clears = true
		c.code[question].target, c.code[separator].target = separator+1, len(c.code)
	}
	if c.depth--; c.depth == 0 && *clears {
		c.goTo(empty, 0)
		*clears = false
	}
	return limit, true
}

// finish moves the operators that wait on the stack to the program, until the start of the expression.
//
// Parameters:
//   - target: the number of the variable for an assignment.
//   - assigns, changes: the last operator is an assignment, or it changes a variable.
func (c *compiler) finish(target int, assigns, changes bool) {
	for len(c.stack) > 0 {
		top := c.stack[len(c.stack)-1]
		if top == openParenthesis || top == openBracket || top == openBrace || top == assign && !assigns || top.changes() && !changes {
			return
		}
		c.pop()
		if top == assign || top.changes() {
			if target < 0 {
				c.fail("assignment to an unknown variable")
			}
			c.last().target = target
			return
		}
	}
}

// pop moves the operator at the top of the stack to the program.
func (c *compiler) pop() {
	c.emit(operators[c.stack[len(c.stack)-1]].instruction)
	c.stack = c.stack[:len(c.stack)-1]
}

// close removes an open bracket from the top of the stack.
func (c *compiler) close(bracket operator) {
	if len(c.stack) == 0 || c.stack[len(c.stack)-1] != bracket {
		c.fail("expected '%s'", operators[bracket].text)
	}
	c.stack = c.stack[:len(c.stack)-1]
}

// conditional replaces "?" or ":" at the top of the stack with a jump.
//
// Parameters:
//   - question, separator: the positions of the jumps in this expression.
func (c *compiler) conditional(question, separator *int) {
	if len(c.stack) == 0 {
		panic(failure{ErrEmpty})
	}
	switch c.stack[len(c.stack)-1] {
	case query:
		if *question != nowhere {
			c.fail("more than one '?' in an expression")
		}
		c.close(query)
		*question = c.goTo(jumpZero, nowhere)
	case colon:
		if *question == nowhere {
			c.fail("':' without '?'")
		}
		c.close(colon)
		c.last().silent = false
		*separator = c.goTo(jump, nowhere)
	}
}

// operator reads an operator and puts it on the stack. The operators on the stack with the same or a higher precedence go to the
// program.
func (c *compiler) operator() operator {
	c.next()
	found := slices.IndexFunc(operators[:plus], func(o struct {
		text       string
		precedence int
		instruction
	}) bool {
		return strings.HasPrefix(c.text[c.at:], o.text)
	})
	if found < 0 {
		c.fail("expected operator")
	}
	o := operator(found)
	if o >= openParenthesis && o <= closeBrace {
		c.fail("not a real operator")
	}
	for len(c.stack) > 0 {
		top := c.stack[len(c.stack)-1]
		if top == openParenthesis || top == assign || top.changes() || operators[top].precedence < operators[o].precedence {
			break
		}
		c.pop()
	}
	c.stack = append(c.stack, o)
	c.at += len(operators[o].text)
	return o
}

// operand compiles an operand, such as a number, a function, or an expression in parentheses. A variable does not become a part of
// the program here.
//
// Parameters:
//   - clears: refer to [compiler.expression].
func (c *compiler) operand(clears *bool) operand {
	none := operand{variable: nowhere}
	first := c.next()
	if first == 0 {
		c.fail("expected operand")
	}
	c.read()
	if c.word != "" {
		return c.name(clears)
	}
	switch first {
	case '(':
		c.stack = append(c.stack, openParenthesis)
		c.at++
		limit, ok := c.expression(")", clears)
		if !ok {
			c.fail("empty expression in parentheses")
		}
		if limit != ')' {
			c.fail("'(' but no ')'")
		}
		c.close(openParenthesis)
		return none
	case '-', '+', '~', '!':
		c.stack = append(c.stack, map[byte]operator{'-': minus, '+': plus, '~': bitNot, '!': logicalNot}[first])
		c.at++
		if c.next() == 0 || c.depth >= deepest {
			c.fail("bad operand after '%c'", first)
		}
		c.depth++
		value := c.operand(clears)
		c.depth--
		if value.fresh {
			c.fail("new variable after '%c'", first)
		}
		if value.named {
			c.emit(instruction{kind: load, target: value.variable})
		}
		c.read()
		return none
	case '#':
		n := 1 + strings.IndexFunc(c.text[c.at+1:]+"\x00", func(r rune) bool { return !strings.ContainsRune("0123456789abcdefABCDEF", r) })
		if words(c.text[c.at+n:]) > 0 || n >= longestWord {
			c.fail("bad hexadecimal color")
		}
		spec, err := colors.Parse(c.text[c.at : c.at+n])
		if err != nil {
			c.fail("%v", err)
		}
		c.color(spec)
		c.at += n
		return none
	}
	if v, n := number.Parse(c.text[c.at:]); n > 0 {
		c.at += n
		c.number(v * c.factor())
		return none
	}
	if text, n := c.property(); n > 0 {
		v, used := number.Parse(text)
		if used == 0 {
			c.fail("the property '%s' is not a number", text)
		}
		c.number(v)
		c.at += n
		return none
	}
	c.fail("expected operand")
	return none
}

// factor reads the letters after a number that multiply it, such as "k" or "Ki".
func (c *compiler) factor() float64 {
	const letters = "yzafpnum.kMGTPEZY"
	exponent, letter := 0, c.here()
	if letter == 0 {
		return 1
	}
	switch i := strings.IndexByte(letters, letter); {
	case i >= 0 && letter != '.':
		exponent = 3*i - 24
	case letter == 'c':
		exponent = -2
	case letter == 'h':
		exponent = 2
	case letter == 'K':
		exponent = 3
	default:
		return 1
	}
	c.at++
	if c.here() == 'i' {
		c.at++
		return pow(2, float64(exponent)/0.3)
	}
	return pow(10, float64(exponent))
}

// color adds a color to the program.
func (c *compiler) color(s colors.Spec) {
	i := instruction{kind: color}
	for channel, v := range []float32{raster.Red: s.Red, raster.Green: s.Green, raster.Blue: s.Blue, raster.Black: s.Black,
		raster.Alpha: s.Alpha} {
		i.color[channel] = unit * float64(v)
	}
	c.emit(i)
}

// property returns the text for an escape such as "%[width]", and the length of the escape. The length is 0 if there is no escape.
func (c *compiler) property() (text string, length int) {
	c.next()
	rest := c.text[c.at:]
	if !strings.HasPrefix(rest, "%[") {
		return "", 0
	}
	level, end := 0, 2
	for ; end < len(rest); end++ {
		if rest[end] == '[' {
			level++
		} else if rest[end] == ']' {
			if level == 0 {
				break
			}
			level--
		}
	}
	if end == len(rest) || end >= longestWord {
		c.fail("the escape is not complete or is too long")
	}
	if c.o.Property != nil {
		text = c.o.Property(rest[:end+1])
	}
	if text == "" {
		c.fail("unknown property '%s'", rest[:end+1])
	}
	return text, end + 1
}

// name compiles an operand that starts with a letter.
//
// Parameters:
//   - clears: refer to [compiler.expression].
func (c *compiler) name(clears *bool) operand {
	none, word := operand{variable: nowhere}, strings.ToLower(c.word)
	if v, found := constants[word]; found {
		c.number(v)
		c.pass()
		return none
	}
	if f, found := functions[word]; found {
		switch {
		case word == "v" && len(c.o.Images) < 2:
			c.fail("symbol 'v' but fewer than two images")
		case isReserved(word):
			c.fail("function '%s' not permitted", c.word)
		case f.kind >= loopDo && f.kind <= choose:
			*clears = true
		}
		c.function(word)
		return none
	}
	if a := c.attribute(); a != nil {
		i := special(0, (*machine).measure)
		i.attribute, i.channel = a, noChannel
		if a.measured != nil && c.skip('.') {
			if i.channel = c.channel(true); i.channel == noChannel {
				c.fail("bad channel qualifier")
			}
		}
		c.emit(i)
		return none
	}
	if s, found := symbols[word]; found {
		c.emit(s)
		c.pass()
		return none
	}
	if spec, n := c.colorName(); n > 0 {
		c.color(spec)
		c.at += n
		return none
	}
	if c.o.Artifact != nil {
		if text, found := c.o.Artifact(c.word); found {
			v, used := number.Parse(text)
			if used == 0 {
				c.fail("the setting '%s' has the value '%s', which is not a number,", c.word, text)
			}
			c.number(v)
			c.pass()
			return none
		}
	}
	if n := words(c.word); n < 2 || n != len(c.word) {
		c.fail("expected operand")
	}
	c.pass()
	i := slices.IndexFunc(c.variables, func(name string) bool { return strings.EqualFold(name, c.word) })
	if i >= 0 {
		return operand{variable: i, named: true}
	}
	c.variables = append(c.variables, c.word)
	return operand{variable: len(c.variables) - 1, named: true, fresh: true}
}

// colorName reads a color with a name, such as "blue", or a color such as "lab(10,20,30)". The length is 0 if there is no color.
func (c *compiler) colorName() (spec colors.Spec, length int) {
	name := strings.ToLower(c.word)
	if name[len(name)-1] == 'a' {
		name = name[:len(name)-1]
	}
	spec, err := colors.Parse(c.word)
	if err == nil && name != "gray" { // The name "gray" is also a color space.
		return spec, len(c.word)
	}
	if _, known := raster.ParseColorspace(name); !known && name != "icc-color" && !strings.HasPrefix(name, "device-") {
		return spec, 0
	}
	rest := c.text[c.at:]
	if !strings.HasPrefix(strings.TrimLeft(rest[len(c.word):], " \t\n\v\f\r"), "(") {
		c.fail("color space without '(...)'")
	}
	length = strings.IndexByte(rest, ')') + 1
	if length == 0 || length > longestWord {
		c.fail("the color has no ')' or is too long")
	}
	if spec, err = colors.Parse(rest[:length]); err != nil {
		return spec, 0
	}
	return spec, length
}

// attribute reads the name of an attribute with its part, such as "page.width". The result is nil if there is no such name.
func (c *compiler) attribute() *attribute {
	a := attributes[strings.ToLower(c.word)]
	if a == nil {
		return nil
	}
	c.pass()
	if a.parts == nil {
		return a
	}
	if c.skip('.') {
		c.read()
		if part := a.parts[strings.ToLower(c.word)]; part != nil {
			c.pass()
			return part
		}
	}
	c.fail("the attribute '%s' needs 'x', 'y', 'width' or 'height'", a.name)
	return nil
}

// channel reads the name of a channel after a dot. The result is noChannel if there is no such name.
//
// Parameters:
//   - measured: the channel is for an attribute.
func (c *compiler) channel(measured bool) channel {
	c.read()
	found, known := channels[strings.ToLower(c.word)]
	if !known {
		return noChannel
	}
	if measured && found.virtual() {
		c.fail("the channel '%s' has no statistics", c.word)
	}
	c.pass()
	return found
}

// function compiles a function with its arguments and qualifiers. The position is at the name.
//
// Parameters:
//   - name: the name in small letters.
func (c *compiler) function(name string) {
	f := functions[name]
	c.pass()
	open, maximum := openParenthesis, f.arguments
	last, limits := byte(')'), ",)"
	switch name {
	case "p", "u":
		open, last, limits = openBracket, ']', ",]"
		if name == "p" && c.next() == '{' {
			open, last, limits = openBrace, '}', ",}"
		}
		if !c.skip(operators[open].text[0]) {
			maximum = 0
		}
	case "v", "s":
		open, last = openBracket, ']'
	default:
		c.expect('(')
	}
	c.stack = append(c.stack, open)
	start := c.at
	if f.kind == epoch {
		c.epoch()
		return
	}
	count, end := c.arguments(name, f.kind, maximum, last, limits)
	if name == "p" || name == "u" || name == "channel" {
		for ; count < f.arguments; count++ {
			c.number(0)
		}
	}
	if count != f.arguments {
		c.fail("the function '%s' expected %d arguments, found %d", name, f.arguments, count)
	}
	if f.arguments == 0 && open == openParenthesis {
		c.expect(')')
	}
	c.close(open)
	f.source = source{channel: noChannel, absolute: last == '}'}
	if end > start {
		f.text = short(c.text[start:])
	}
	name = c.qualify(name, &f.source)
	if f.kind >= loopDo {
		return
	}
	i := functions[name]
	if name == "u" && f.attribute == nil {
		if p := c.last(); p.kind == constant && p.value == 0 {
			c.code = c.code[:len(c.code)-1]
			i = functions["u0"]
		}
	}
	i.source = f.source
	c.emit(i)
	if name == "debug" || name == "rand" {
		c.inOrder = true
	}
}

// arguments compiles the arguments of a function, and the jumps of a loop. It returns the number of arguments and the position after
// them.
//
// Parameters:
//   - name, kind: the function.
//   - maximum: the largest number of arguments.
//   - last: the character after the last argument.
//   - limits: the characters after each argument.
func (c *compiler) arguments(name string, kind kind, maximum int, last byte, limits string) (count, end int) {
	marks := [4]int{len(c.code), nowhere, nowhere, nowhere} // The positions in the program before and after each argument.
	if kind == loopDo {
		c.goTo(jump, nowhere)
	}
	limit := last
	for count < maximum {
		var ok bool
		if limit, ok = c.list(limits); ok {
			count++
		} else {
			if c.here() == 0 {
				c.fail("the function '%s' expected '%c'", name, last)
			}
			if limit == 0 {
				break
			}
			if name == "p" || kind == choose {
				c.number(0)
				count++
			}
		}
		if !ends(limits, limit) {
			c.fail("the function '%s' expected one of '%s' after expression but found '%c'", name, limits, limit)
		}
		if count > 0 && count < len(marks) {
			if marks[count] != nowhere {
				c.fail("the function '%s' has an empty argument", name)
			}
			marks[count] = len(c.code)
			c.mark(kind, count, &marks)
		}
		if limit == last {
			end = c.at
			break
		}
	}
	if limit != last {
		c.fail("the function '%s' has arguments that do not end with '%c'", name, last)
	}
	switch kind {
	case loopWhile:
		c.code[marks[1]].target = marks[2] + 1
	case loopDo:
		c.code[marks[0]].target, c.code[marks[1]].target = marks[1]+1, marks[2]+1
	case loopFor:
		c.code[marks[2]].target = marks[3]
	case choose:
		c.code[marks[1]].target, c.code[marks[2]].target = marks[2]+1, marks[3]
	}
	return count, end
}

// mark adds the jumps after an argument of a function that controls the program.
//
// Parameters:
//   - kind: the function.
//   - count: the number of arguments until now.
//   - marks: the positions of the arguments. Refer to [compiler.arguments].
func (c *compiler) mark(kind kind, count int, marks *[4]int) {
	switch {
	case kind == choose && count == 1:
		c.goTo(jumpZero, nowhere)
	case kind == choose && count == 2:
		c.goTo(jump, nowhere)
	case (kind == loopWhile || kind == loopDo) && count == 1:
		c.goTo(jumpZero, nowhere)
		c.goTo(empty, 0) // Remove the values from the loop before.
	case kind == loopWhile && count == 2:
		c.last().silent = true
		c.goTo(jump, marks[0])
	case kind == loopDo && count == 2:
		c.last().silent = true
		c.goTo(jump, marks[0]+1)
	case kind == loopFor && count == 1:
		c.last().silent = true
	case kind == loopFor && count == 2:
		c.goTo(jumpZero, nowhere)
		c.last().silent = false // The result of the function can be necessary.
		c.goTo(empty, 0)
	case kind == loopFor && count == 3:
		c.last().silent = true
		c.goTo(jump, marks[1])
		marks[3] = len(c.code)
	}
}

// qualify reads the names after a function, such as ".r" or ".p{1,2}". It returns the name of the function for the program.
//
// Parameters:
//   - name: the function.
//   - s: the function writes the channel and the attribute here.
func (c *compiler) qualify(name string, s *source) string {
	if !c.skip('.') {
		return name
	}
	hasImage := name == "u" || name == "v" || name == "s"
	point := false
	if hasImage {
		if c.read(); strings.EqualFold(c.word, "p") {
			c.function("p")
			p := *c.last() // The point becomes a part of this function.
			c.code = c.code[:len(c.code)-1]
			s.channel, s.absolute, point = p.channel, p.absolute, true
			name = map[string]string{"u": "up", "v": "vp", "s": "sp"}[name]
		}
	}
	if s.channel == noChannel && (hasImage || name == "p") && name != "sp" {
		s.channel = c.channel(false)
	}
	if s.channel == noChannel && hasImage && !point {
		c.read()
		s.attribute = c.attribute()
	}
	if c.skip('.') && s.channel == noChannel && s.attribute != nil {
		s.channel = c.channel(false)
	}
	switch {
	case !point && s.channel == noChannel && s.attribute == nil:
		c.fail("the function '%s' has a bad qualifier '%s'", name, c.word)
	case !point && s.channel == channel(All) && s.attribute == nil:
		c.fail("the function '%s' has a bad composite qualifier '%s'", name, c.word)
	case s.attribute != nil && s.channel != noChannel && (s.attribute.measured == nil || s.channel.virtual()):
		c.fail("the attribute '%s' cannot have the channel '%s'", s.attribute.name, c.word)
	}
	return name
}

// epoch compiles the argument of the function epoch(), which must be a property with a date. The result is the number of seconds since
// the year 1970.
func (c *compiler) epoch() {
	text, n := c.property()
	if n == 0 {
		c.fail("the function 'epoch' expected a date property")
	}
	text, _, _ = strings.Cut(text, ".") // A fraction of a second has no effect.
	date, err := time.Parse("2006-1-2T15:4:5Z07:00", text)
	if err != nil {
		if date, err = time.ParseInLocation("2006-1-2T15:4:5", text, time.Local); err != nil {
			c.fail("the function 'epoch' expected a date property, found '%s'", text)
		}
	}
	c.number(float64(date.Unix()))
	c.at += n
	c.expect(')')
	c.close(openParenthesis)
}
