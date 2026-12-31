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
package number

import (
	"math"
	"testing"
)

// TestParse examines numbers and the text after them.
func TestParse(t *testing.T) {
	for _, test := range []struct {
		text  string
		value float64
		n     int
	}{
		{"12", 12, 2}, {" -1.5x", -1.5, 5}, {".5", 0.5, 2}, {"5.", 5, 2}, {"1e2%", 100, 3}, {"1e+", 1, 1}, {"1e", 1, 1},
		{"0x1F ", 31, 4}, {"-0x10", -16, 5}, {"0x", 0, 1}, {"inf", math.Inf(1), 3}, {"-Infinity", math.Inf(-1), 9},
		{"", 0, 0}, {"abc", 0, 0}, {"+", 0, 0}, {".", 0, 0}, {"-.e5", 0, 0}, {"1e999", math.Inf(1), 5}, {"+7", 7, 2},
	} {
		if value, n := Parse(test.text); value != test.value || n != test.n {
			t.Errorf("Parse(%q) = %v, %d and not %v, %d", test.text, value, n, test.value, test.n)
		}
	}
	if value, n := Parse("nano"); !math.IsNaN(value) || n != 3 {
		t.Errorf("Parse(nano) = %v, %d", value, n)
	}
}

// TestParseSize examines the prefixes of a number of bytes.
func TestParseSize(t *testing.T) {
	for text, want := range map[string]float64{
		"": 0, "100": 100, "50%": 50, "1.5KB": 1500, "2k": 2000, "3MB": 3e6, "4 MB": 4, "2KiB": 2048, "1MiB": 1 << 20, "7B": 7, "5m": 5,
		"8KP": 8000, "512MiB": 512 << 20, "1e3": 1000, "3hB": 300, "7%": 7, "x": 0, "1GB": 1e9, "4Ki": 4096, "2P": 2e15,
	} {
		if value := ParseSize(text); value != want {
			t.Errorf("ParseSize(%q) = %v and not %v", text, value, want)
		}
	}
}

// BenchmarkPow measures the functions with fused operations. It shows if they stay fast after Go interrupts the calculation.
func BenchmarkPow(b *testing.B) {
	for _, f := range []struct {
		name string
		call func(x float64) float64
	}{
		{"Pow", func(x float64) float64 { return Pow(x, 1/2.2) }},
		{"QuickExp", QuickExp},
		{"Tanh", Tanh},
		{"Exp", Exp},
		{"Hypot", func(x float64) float64 { return Hypot(x, 1) }},
		{"SinCos", func(x float64) float64 { sin, _ := SinCos(x); return sin }},
		{"math.Pow", func(x float64) float64 { return math.Pow(x, 1/2.2) }},
	} {
		b.Run(f.name, func(b *testing.B) {
			x, total := 0.0, 0.0
			for b.Loop() {
				x = math.Mod(x+0.001, 1)
				total += f.call(x)
			}
			if math.IsNaN(total) {
				b.Fatal("the total is not a number")
			}
		})
	}
}
