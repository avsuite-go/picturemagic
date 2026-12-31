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

package postscript

import (
	"bytes"
	"compress/zlib"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// run executes a program, and returns its output and the objects on the stack.
//
// Parameters:
//   - program: the text of the program.
//   - limits: the limits.
func run(program string, limits Limits) (string, error) {
	var out strings.Builder
	in := New(limits)
	in.Output = &out
	err := in.Run(strings.NewReader(program))
	for i, o := range in.stack {
		if i > 0 || out.Len() > 0 {
			out.WriteByte(' ')
		}
		out.WriteString(o.text())
	}
	return out.String(), err
}

// TestPrograms compares the objects on the stack after small programs. The results are from the PostScript Language Reference Manual.
func TestPrograms(t *testing.T) {
	for program, want := range map[string]string{
		// The syntax.
		"1 -2 +3 1.5 -.002 1e3 16#FFfe 8#17 2#1000": "1 -2 3 1.5 -0.002 1000.0 65534 15 8",
		"2147483648 1.":                        "2.14748e+09 1.0",
		`(a(b)c\)\\\101\n\7x) length`:          "11",
		"(a\\\nb\r\nc) length":                 "4",
		"<48 65 6C6C6f7> <~87cURDZ~>":          "Hellop Hello",
		"/a/b % a comment\n/c//true":           "a b c true",
		"{1 {2} [3]} length":                   "5",
		"<</a 1 /b 2>> dup /b get exch length": "2 2",
		// The stack.
		"1 2 3 3 1 roll": "3 1 2", "1 2 3 3 -1 roll": "2 3 1", "1 2 3 2 copy": "1 2 3 2 3", "5 6 7 1 index": "5 6 7 6",
		"1 mark 2 3 counttomark 4 1 roll cleartomark": "1 2", "1 2 exch pop count": "2 1",
		// Numbers.
		"3 4 add 9.9 1.1 add 3 2 div 7 -2 idiv -5 3 mod":                     "7 11.0 1.5 -3 -2",
		"3.2 ceiling 6.5 round -6.5 round -4.8 floor -4.8 truncate 99 round": "4.0 7.0 -6.0 -5.0 -4.0 99",
		"0 1 atan 1 0 atan -100 0 atan 4 4 atan":                             "0.0 90.0 270.0 45.0", "30 sin 90 cos 9 .5 exp 100 log": "0.5 0.0 3.0 2.0",
		"2147483647 1 add": "2.14748e+09", "7 3 bitshift 142 -3 bitshift": "56 17", "52 7 and 17 5 or not true false xor": "4 -22 true",
		"1 srand rand rand": "16807 282475249",
		// Comparisons.
		"4.0 4 eq (abc) /abc eq [1] dup eq [1] [1] eq": "true true true false", "(abc) (abd) lt 4.2 4 ge": "true true",
		// Arrays, strings and dictionaries.
		"[1 2 3] dup 1 (x) put aload pop":                                                   "1 x 3",
		"(abcde) 1 3 getinterval dup 0 65 put":                                              "Acd",
		"[5 4 3] dup 1 [9] putinterval {} forall":                                           "5 9 3",
		"(abbc) (bb) search (abbc) (x) search":                                              "c bb a true abbc false",
		"(abbc) (ab) anchorsearch (abbc) (b) anchorsearch":                                  "bc ab true abbc false",
		"1 2 3 3 array astore length (ab) {} forall":                                        "3 97 98",
		"/a 5 def a /a 6 store a 1 dict begin /a 7 def a end a /zz where /a where exch pop": "5 6 7 6 false true",
		"5 dict dup /a 1 put dup /a known exch /b known":                                    "true false", "<</a 1>> dup /a undef length": "0",
		"[1 2] cvx exec {3 4} aload pop": "1 2 3 4", "/a{b 1 add}def /b 3 def a": "4",
		// Control.
		"0 1 1 4 {add} for 3 -.5 2 {} for":                     "10 3.0 2.5 2.0",
		"1 3 {2 mul} repeat 0 {1 add dup 5 eq {exit} if} loop": "8 5",
		"true {1} {2} ifelse false {1} {2} ifelse":             "1 2", "{1 stop 2} stopped {1 2} stopped": "1 true 1 2 false",
		"{1 0 div} stopped $error /errorname get $error /command get": "1 0 true undefinedresult div",
		"{xyz} stopped $error /errorname get":                         "true undefined",
		"errordict /undefined {pop (caught)} put xyz 5":               "caught 5",
		"{(a) 1 add} stopped exch":                                    "a true 1",
		"/f {dup 0 eq {pop} {1 sub f} ifelse} def 100000 f (done)":    "done",
		"1 quit 2": "1",
		// Types.
		"1 type 1. type () type /a type {} type mark type null type /add load type":     "integertype realtype stringtype nametype arraytype marktype nulltype operatortype",
		"(3.7) cvi (16#10) cvr 3.9 cvi 123 10 string cvs 200 16 10 string cvrs (a) cvn": "3 16.0 3 123 C8 a",
		"{a} xcheck /a cvx xcheck /a xcheck":                                            "true true false",
		// Files.
		"currentfile 5 string readstring\nabcde 1":        "abcde true 1",
		"currentfile 3 string readhexstring\n61 62\n63 1": "abc true 1",
		"currentfile 9 string readline\nab\r\n1":          "ab true 1",
		"(12 (a) x) token pop exch token pop exch pop":    "12 a",
		"() token": "false",
		"currentfile /ASCIIHexDecode filter 9 string readstring\n616263> 1":                                "abc false 1",
		"{currentfile /ASCII85Decode filter dup 5 string readstring pop exch flushfile} exec\n87cURDZ~> 1": "Hello 1",
		"(\x02abc\xfed\x80) /RunLengthDecode filter 9 string readstring":                                   "abcddd false",
		"currentfile 0 (END) /SubFileDecode filter 20 string readstring\nab ENEND 1":                       "ab EN false 1",
		"currentfile 4 () /SubFileDecode filter 20 string readstring\nabcd 1":                              "abcd false 1",
		"(ab) cvx pop currentfile cvx exec 1 2 add":                                                        "3",
		"{(1 2 ) cvx exec} exec add 5 (x) print":                                                           "x 3 5",
		"<80 0B 60 50 22 0C 0C 85 01> /LZWDecode filter 20 string readstring exch length exch":             "10 false",
		// Each procedure contains the one before two times. The operator "bind" must examine each of them only one time.
		"/a {1} def 60 {/a [/a load cvx dup] cvx def} repeat /a load bind length": "2",
		// Save points and resources.
		"/a 1 def /b [1] def save /a 2 def b 0 5 put restore a b 0 get":                             "1 1",
		"save dup restore {restore} stopped $error /errorname get exch pop":                         "--nostringval-- invalidrestore",
		"/F <</x 1>> /Font defineresource pop /F /Font findresource /x get /G /Font resourcestatus": "1 false",
	} {
		if got, err := run(program, DefaultLimits); err != nil || got != want {
			t.Errorf("%q gives %q and the error %v, not %q", program, got, err, want)
		}
	}
}

// TestErrors makes sure that incorrect programs stop with the correct error.
func TestErrors(t *testing.T) {
	for program, want := range map[string]error{
		"pop": ErrStackUnderflow, "/a {1 add} bind def a": ErrStackUnderflow, "(a) 1 add": ErrTypeCheck, "abc": ErrUndefined, "(a": ErrSyntax, "}": ErrSyntax, "{1": ErrSyntax, ")": ErrSyntax,
		"[1] 1 get": ErrRangeCheck, "-1 array": ErrRangeCheck, "2000000000 array": ErrLimitCheck, "]": ErrUnmatchedMark, "end": ErrDictStackUnderflow,
		"/a {1 a pop} def a": ErrLimitCheck, "{1} loop": ErrStackOverflow, "-1 ln": ErrRangeCheck, "(x) (r) file": ErrUndefinedFile,
		"{{}loop}exec": ErrWork, "/a {a} def a": ErrWork, "{10000 array pop} loop": ErrMemory, "1e38 1e38 mul": ErrUndefinedResult,
		strings.Repeat("{", 2000): ErrLimitCheck,
	} {
		if _, err := run(program, Limits{Steps: 5_000_000, Memory: 1 << 25}); !errors.Is(err, want) {
			t.Errorf("%.30q: the error is %v, not %v", program, err, want)
		}
	}
}

// encrypt is the opposite of the operator "eexec".
func encrypt(text string) []byte {
	key, out := uint16(55665), []byte{}
	for _, c := range []byte("\xff\x00\x00\x00" + text) {
		e := c ^ byte(key>>8)
		key = (uint16(e)+key)*52845 + 22719
		out = append(out, e)
	}
	return out
}

// TestEncryption runs a program with an encrypted part, as in a Type 1 font.
func TestEncryption(t *testing.T) {
	secret := encrypt("/a 5 def currentdict systemdict eq mark currentfile closefile\n")
	for name, text := range map[string]string{"binary": string(secret), "digits": hex.EncodeToString(secret)} {
		got, err := run("currentfile eexec\n"+text+"\n000000 cleartomark a", DefaultLimits)
		if want := "true 5"; err != nil || got != want {
			t.Errorf("%s: the result is %q and the error %v", name, got, err)
		}
	}
}

// TestFlate reads compressed data with and without a predictor. The program continues immediately after the data.
func TestFlate(t *testing.T) {
	for settings, c := range map[string][2]string{
		"":                             {"abcdef", "abcdef"},
		"<</Predictor 12 /Columns 3>>": {"\x02abc\x02\x01\x01\x01", "abcbcd"},
		"<</Predictor 15 /Columns 3>>": {"\x01a\x01\x01\x04\x00\x01\x00", "abcacc"},
		"<</Predictor 2 /Columns 3>>":  {"a\x01\x01b\x01\x01", "abcbcd"},
	} {
		var b bytes.Buffer
		z := zlib.NewWriter(&b)
		z.Write([]byte(c[0]))
		z.Close()
		got, err := run(fmt.Sprintf("currentfile %s /FlateDecode filter 6 string readstring\n%s 7", settings, &b), DefaultLimits)
		if want := c[1] + " true"; err != nil || !strings.HasPrefix(got, want) {
			t.Errorf("%q gives %q and the error %v, not %q", settings, got, err, want)
		}
	}
}

// BenchmarkRun measures a loop with calculations.
func BenchmarkRun(b *testing.B) {
	for b.Loop() {
		if _, err := run("/f {dup mul 7 mod} def 0 1 1 40000 {f add} for", DefaultLimits); err != nil {
			b.Fatal(err)
		}
	}
}

// FuzzRun makes sure that no program stops the caller.
func FuzzRun(f *testing.F) {
	f.Add("/a 1 def [1 2 {3} (x)] {pop} forall <</b 2>> begin b end save restore")
	f.Add("currentfile <</Predictor 12 /Columns 3>> /LZWDecode filter 20 string readstring (a) token 3 1 roll")
	f.Fuzz(func(t *testing.T, program string) { run(program, Limits{Steps: 100_000, Memory: 1 << 22}) })
}
