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

// Changed: ported to Go from ListPolicyInfo and ListMagickResourceInfo of MagickCore, and MagickWand/operation.c in ImageMagick
// 7.1.2-39.

package command

import (
	"fmt"
	"math"
	"os"
	"runtime"

	"github.com/avsuite-go/picturemagic/format"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/policy"
	"github.com/avsuite-go/picturemagic/raster"
)

// init registers the options for the limits.
func init() {
	Register("limit", Handler{Set: func(c *Call) error {
		limit, found := policy.FindLimit(c.Arg())
		if !found {
			return fmt.Errorf("unrecognized resource type '%s' '%s'", c.Option.Name, c.Arg())
		}
		return c.setLimit(limit, c.Args[1])
	}})
	Register("cache", Handler{Set: func(c *Call) error {
		if c.Plus() {
			return nil
		}
		if _, n := number.Parse(c.Arg()); n == 0 && c.Arg() != "unlimited" {
			return c.Invalid(c.Arg())
		}
		if err := c.setLimit(policy.Memory, c.Arg()); err != nil {
			return err
		}
		v := c.Resources.Get(policy.Memory)
		if v < policy.Unlimited/2 {
			v *= 2
		}
		c.Resources.Set(policy.Map, v)
		return nil
	}})
}

// UsePolicy sets the security rules, and the usual limits of the program. The limits are for all images of the process, thus only
// one session can use this function.
//
// Parameters:
//   - p: the rules.
func (s *Session) UsePolicy(p *policy.Policy) {
	s.Policy, s.Resources = p, policy.NewResources(p)
	raster.SetGuard(s.Resources.CheckImage)
	runtime.GOMAXPROCS(int(s.Resources.Get(policy.Threads)))
}

// setLimit changes a limit to the value that the user gives.
//
// Parameters:
//   - limit: the limit.
//   - text: the value, such as "512MiB" or "unlimited".
func (c *Call) setLimit(limit policy.Limit, text string) error {
	if err := c.Resources.Parse(limit, text); err != nil {
		return c.Invalid(text)
	}
	if limit == policy.Threads {
		runtime.GOMAXPROCS(int(c.Resources.Get(limit)))
	}
	return nil
}

// limits returns the limits for the reader of a file.
func (s *Session) limits() *format.Limits {
	side := func(l policy.Limit) int { return int(min(s.Resources.Get(l), math.MaxInt32)) }
	return &format.Limits{Width: side(policy.Width), Height: side(policy.Height), Memory: s.Resources.Samples()}
}

// policyValue returns a value from the domain "system" of the security rules, or an empty text.
func (s *Session) policyValue(name string) string {
	v, _ := s.Policy.Value(policy.System, name)
	return v
}

// ReadData returns the contents of a file, if the security rules permit this.
//
// Parameters:
//   - path: the name of the file.
func (s *Session) ReadData(path string) ([]byte, error) {
	if err := s.Policy.CheckPath(policy.Read, path); err != nil {
		return nil, err
	}
	return os.ReadFile(path)
}

// readList returns the contents of a file that the user gives with "@". The security rules can deny the name with this character.
//
// Parameters:
//   - path: the name of the file, without "@".
func (s *Session) readList(path string) ([]byte, error) {
	if err := s.Policy.CheckPath(policy.Read, "@"+path); err != nil {
		return nil, err
	}
	return s.ReadData(path)
}

// listPolicy writes the security rules.
func listPolicy(s *Session) {
	source := ""
	for _, r := range s.Policy.Rules() {
		if r.Hidden {
			continue
		}
		if r.Source != source {
			source = r.Source
			fmt.Fprintf(s.Stdout, "\nPath: %s\n", source)
		}
		fmt.Fprintf(s.Stdout, "  Policy: %v\n", r.Domain)
		if r.Domain.HasValue() {
			s.listText("name", r.Name)
			s.listText("value", r.Value)
		}
		if !r.Domain.HasValue() || r.Pattern != "" {
			s.listText("rights", r.Rights.String())
			s.listText("pattern", r.Pattern)
		}
	}
}

// listText writes a line of a rule. An empty text gives no line.
func (s *Session) listText(title, text string) {
	if text != "" {
		fmt.Fprintf(s.Stdout, "    %s: %s\n", title, text)
	}
}

// listResources writes the limits.
func listResources(s *Session) {
	size := func(l policy.Limit, unit string) string {
		v := s.Resources.Get(l)
		if v == policy.Unlimited && l != policy.Area {
			return "unlimited"
		}
		return formatSize(v, unit == "B", unit, s.Precision())
	}
	plain := func(l policy.Limit) string { return number.Format(float64(s.Resources.Get(l)), 17) }
	duration := "unlimited"
	if v := s.Resources.Get(policy.Time); v != policy.Unlimited {
		duration = policy.FormatTime(v)
	}
	fmt.Fprintln(s.Stdout, "Resource limits:")
	for _, line := range [][2]string{
		{"Width", size(policy.Width, "P")}, {"Height", size(policy.Height, "P")}, {"Area", size(policy.Area, "P")},
		{"List length", size(policy.ListLength, "")}, {"Memory", size(policy.Memory, "B")}, {"Map", size(policy.Map, "B")},
		{"Disk", size(policy.Disk, "B")}, {"File", plain(policy.Files)}, {"Thread", plain(policy.Threads)},
		{"Throttle", plain(policy.Throttle)}, {"Time", duration},
	} {
		fmt.Fprintf(s.Stdout, "  %s: %s\n", line[0], line[1])
	}
}
