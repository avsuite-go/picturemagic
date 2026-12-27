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

// Changed: ported to Go from MagickWand/compare.c in ImageMagick 7.1.2-39.

package operators

import (
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/compare"
	"github.com/avsuite-go/picturemagic/composite"
	"github.com/avsuite-go/picturemagic/geometry"
	"github.com/avsuite-go/picturemagic/internal/number"
	"github.com/avsuite-go/picturemagic/raster"
	"github.com/avsuite-go/picturemagic/statistics"
)

const (
	codeDifferent = 1 // The exit code for images that are different.
	codeError     = 2 // The exit code for an error.

	usualThreshold = -1          // The usual value of -similarity-threshold. The search then examines all positions.
	usualLimit     = 1 / math.Pi // The usual value of -dissimilarity-threshold.
	tolerance      = 1e-6        // The largest distance of images that are equal.
)

// compareOptions has the names of the options that the tool permits.
const compareOptions = ` adjoin alpha authenticate auto-orient background brightness-contrast cache channel colorspace compose compress
 concurrent crop debug decipher define delete density depth dissimilarity-threshold distort duration encipher extract format fuzz gravity
 help highlight-color identify interlace level limit list log lowlight-color matte metric monitor negate passphrase precision profile
 quality quantize quiet read-mask regard-warnings repage resize respect-parentheses rotate sampling-factor seed separate set
 sigmoidal-contrast similarity-threshold size subimage-search synchronize taint transparent-color trim type verbose version virtual-pixel
 write write-mask `

// init registers the tool.
func init() {
	command.RegisterTool("compare", &command.Tool{
		Usage: "Usage: picmagic compare [ {option} ... ] {image} {image} {output_image}\n\nThe program shows how different two images are, " +
			"and writes an image with the differences.\nThe option -metric selects the method. The option -subimage-search finds the second " +
			"image in the first.\nThe exit code is 0 for equal images, 1 for different images and 2 for an error.\n",
		ErrorCode: codeError,
		Run: func(s *command.Session, args []string) error {
			t := &compareTool{Call: &command.Call{Session: s}, threshold: usualThreshold, limit: usualLimit}
			return t.run(args)
		},
	})
}

// compareTool is the tool "compare".
type compareTool struct {
	*command.Call
	metric    compare.Metric
	search    bool    // Find the second image in the first.
	threshold float64 // The search stops when it finds a value that is as good as this one.
	limit     float64 // The program shows a warning if the best distance of the search is not less than this one.
	format    string  // The text to show at the end, with percent escapes.
	warnings  []error // The warnings to show after the result.
}

// comparedImages is the result of the comparison.
type comparedImages struct {
	first, second *command.Picture
	list          []*command.Picture // The images to write.
	distance      compare.Result
	found         compare.Found // The result of the search.
	scale         float64       // The factor for the first number of the result.
}

// run does the command line.
//
// Parameters:
//   - args: the arguments after the name of the tool.
func (t *compareTool) run(args []string) error {
	last := len(args) - 1
	if last < 1 {
		return fmt.Errorf("missing required argument")
	}
	if done, err := t.Collect(args[:last], command.Collection{Permitted: optionNames(compareOptions), Own: t.option}); done || err != nil {
		return err
	}
	if len(t.Images) < 2 {
		return fmt.Errorf("missing an image filename '%s'", args[last-1])
	}
	r, err := t.compare(t.Images[0], t.Images[1])
	if err != nil {
		return err
	}
	if t.Verbose() {
		err = t.details(r)
	} else {
		t.summary(r)
	}
	if err == nil {
		t.Images = r.list
		err = t.Write(r.list, args[last])
	}
	for _, w := range t.warnings {
		t.Warn(w)
	}
	if err != nil {
		return err
	}
	if t.format != "" {
		text, err := t.Expand(r.list[0], t.format)
		if err != nil {
			return err
		}
		fmt.Fprint(t.Stdout, text)
	}
	if d := math.Abs(r.distance.Overall); t.metric == compare.PeakSignalToNoise && d < 1-tolerance ||
		t.metric != compare.PeakSignalToNoise && d > tolerance {
		return command.ExitError{Code: codeDifferent}
	}
	return nil
}

// optionNames returns the function that tells if a tool permits an option.
//
// Parameters:
//   - text: the names of the options without their signs, with spaces between them.
func optionNames(text string) func(name string) bool {
	names := strings.Fields(text)
	return func(name string) bool {
		return command.FindOption(name) != nil && slices.Contains(names, strings.ToLower(name[1:]))
	}
}

// option does the options that only this tool has.
//
// Parameters:
//   - o: the option.
//   - args: its arguments.
func (t *compareTool) option(o *command.Option, args []string) (known bool, err error) {
	value := func(usual float64) float64 {
		if len(args) == 0 {
			return usual
		}
		if !geometry.IsValid(args[0]) {
			err = fmt.Errorf("invalid argument for option '%s': %s", o.Name, args[0])
		}
		v, _ := number.Parse(args[0])
		return v
	}
	switch o.Name {
	case "-metric":
		name, known := command.MatchName("metric", args[0])
		if !known {
			return true, fmt.Errorf("unrecognized metric type '%s'", args[0])
		}
		t.metric, _ = compare.ParseMetric(name)
	case "-subimage-search", "+subimage-search":
		t.search = o.Name[0] == '-'
	case "-similarity-threshold", "+similarity-threshold":
		t.threshold = value(usualThreshold)
	case "-dissimilarity-threshold", "+dissimilarity-threshold":
		t.limit = value(usualLimit)
	case "-format":
		t.format = args[0]
		return false, nil // The option -identify also uses this text.
	default:
		return false, nil
	}
	return true, err
}

// compare compares two images, and makes the image with the differences.
//
// Parameters:
//   - p, q: the images.
func (t *compareTool) compare(p, q *command.Picture) (*comparedImages, error) {
	r := &comparedImages{first: p, second: q}
	first, second, o := side(t.Call, p), side(t.Call, q), comparison(t.Call, p)
	if t.search {
		if err := t.find(r, first, second, o); err != nil {
			return nil, err
		}
		canvas, err := composite.Apply(p.Image, q.Image, composite.Copy,
			composite.Options{X: r.found.X, Y: r.found.Y, Area: composite.SourceArea, Channels: p.Selection})
		if err != nil {
			return nil, err
		}
		second.Image = canvas
	}
	var err error
	if r.distance, err = compare.Measure(first, second, t.metric, o); err != nil {
		return nil, err
	}
	difference, err := highlight(t.Call, p, first, second, r.distance, o)
	if err != nil {
		return nil, err
	}
	difference.Page = raster.Page{}
	r.list = append([]*command.Picture{difference}, r.list...)
	if t.search {
		// The distance is that of the small image.
		second.Image = q.Image
		if first, second, err = compare.Part(first, second, t.metric, r.found.X, r.found.Y); err != nil {
			return nil, err
		}
		o.Extend = false
		if r.distance, err = compare.Measure(first, second, t.metric, o); err != nil {
			return nil, err
		}
	}
	t.check(r)
	return r, nil
}

// find does the search for the second image in the first.
//
// Parameters:
//   - r: the result. The function adds the position and the image of the values.
//   - first, second: the images.
//   - o: the settings of the comparison.
func (t *compareTool) find(r *comparedImages, first, second compare.Side, o compare.Options) error {
	settings := compare.SearchOptions{Options: o, Overlap: compare.UsualOverlap}
	if text, found := t.Setting(r.first, "compare:virtual-pixels"); found {
		settings.InsideOnly = !isTrue(text)
	}
	if text, found := t.Setting(r.first, "compare:subimage-overlap"); found {
		settings.Overlap, _ = number.Parse(text)
		if strings.Contains(text, "%") {
			settings.Overlap /= 100
		}
		settings.Overlap = min(max(settings.Overlap, 0), 1)
	}
	if t.threshold != usualThreshold {
		settings.Threshold = &t.threshold
	}
	var err error
	if r.found, err = compare.Search(first, second, t.metric, settings); err != nil {
		if errors.Is(err, compare.ErrSmall) {
			return fmt.Errorf("%w '%s'", err, r.first.File)
		}
		return err
	}
	for name, v := range map[string]float64{"similarity": r.found.Value, "similarity.offset.x": float64(r.found.X),
		"similarity.offset.y": float64(r.found.Y)} {
		r.first.Properties.Set(name, number.Format(v, t.Precision()))
	}
	values := r.first.With(r.found.Map)
	values.Page = raster.Page{}
	r.list = []*command.Picture{values}
	unlike := r.found.Value >= t.limit
	if t.metric == compare.PeakSignalToNoise {
		unlike = r.found.Value < number.Reciprocal(t.limit)
	} else if t.metric.Likeness() {
		unlike = 1-r.found.Value >= t.limit
	}
	if unlike {
		t.warnings = append(t.warnings, fmt.Errorf("images too dissimilar '%s'", r.first.File))
	}
	return nil
}

// check selects the scale of the result, and finds images for which the metric is not useful.
//
// Parameters:
//   - r: the result.
func (t *compareTool) check(r *comparedImages) {
	r.scale = raster.Max
	constant := false
	switch t.metric {
	case compare.Absolute, compare.DifferentPixels:
		width, height := r.first.Width(), r.first.Height()
		if o := comparison(t.Call, r.first); o.Extend {
			width, height = max(width, r.second.Width()), max(height, r.second.Height())
		} else {
			width, height = min(width, r.second.Width()), min(height, r.second.Height())
		}
		r.scale = float64(width) * float64(height)
	case compare.DotProductCorrelation, compare.PhaseCorrelation, compare.NormalizedCrossCorrelation:
		constant = true
	case compare.PerceptualHash:
		r.scale, constant = 1, !t.search
	case compare.PeakAbsolute:
		if t.search && r.first.Width() == r.second.Width() && r.first.Height() == r.second.Height() {
			t.warnings = append(t.warnings, fmt.Errorf("subimage search metric is unreliable for equal-sized images (%v)", t.metric))
		}
	case compare.PeakSignalToNoise:
		r.scale = 120 // The number of decibels for equal images.
	}
	if low, high := statistics.Range(r.second.Image, r.second.Selection); constant && math.Abs(high-low) < 1e-12 {
		t.warnings = append(t.warnings, fmt.Errorf("search metric is unreliable for constant-color images (%v)", t.metric))
	}
}

// summary shows the distance in one line, without a line end.
//
// Parameters:
//   - r: the result.
func (t *compareTool) summary(r *comparedImages) {
	scaled, distance := t.text(r.scale*r.distance.Overall), t.text(r.distance.Overall)
	if t.metric == compare.MeanPerPixel && !t.search {
		distance += ", " + t.text(r.distance.Largest)
	}
	fmt.Fprintf(t.Stderr, "%s (%s)", scaled, distance)
	if t.search {
		fmt.Fprintf(t.Stderr, " @ %d,%d [%s]", r.found.X, r.found.Y, t.text(r.found.Value))
	}
}

// text returns the text of a number, with the precision of the user.
func (t *compareTool) text(v float64) string { return number.Format(v, t.Precision()) }

// details shows the distance of each channel. As in ImageMagick, this is the distance of the full images, also after a search.
//
// Parameters:
//   - r: the result.
func (t *compareTool) details(r *comparedImages) error {
	distance, err := compare.Measure(side(t.Call, r.first), side(t.Call, r.second), t.metric, comparison(t.Call, r.first))
	if err != nil {
		return err
	}
	w := t.Stderr
	fmt.Fprintf(w, "Image: %s\n", r.first.File)
	if r.first.Width() != r.second.Width() || r.first.Height() != r.second.Height() {
		fmt.Fprintf(w, "Offset: %d,%d\n", r.found.X, r.found.Y)
	}
	fmt.Fprintf(w, "  Channel distortion: %v\n", t.metric)
	switch t.metric {
	case compare.Undefined:
	case compare.MeanPerPixel:
		overall := t.text(distance.Overall)
		fmt.Fprintf(w, "    %s (%s, %s)\n", overall, overall, t.text(distance.Largest))
	default:
		for _, name := range channelNames(r.first.Image) {
			fmt.Fprintf(w, "    %s: %s\n", name, t.values(r, t.channel(r.first.Image, distance, channelNumbers[name])))
		}
		fmt.Fprintf(w, "    all: %s\n", t.values(r, distance.Overall))
	}
	if t.search {
		fmt.Fprintf(w, "   Offset: %d,%d\n   Similarity metric: %s\n   Similarity threshold: %s\n   Dissimilarity threshold: %s\n",
			r.found.X, r.found.Y, t.text(r.found.Value), t.text(t.threshold), t.text(t.limit))
	}
	return nil
}

// values returns the text for one distance. For some metrics, it has also the distance without the scale.
//
// Parameters:
//   - r: the result.
//   - distance: the distance.
func (t *compareTool) values(r *comparedImages, distance float64) string {
	switch t.metric {
	case compare.Fuzz, compare.MeanAbsolute, compare.MeanSquared, compare.PeakAbsolute, compare.RootMeanSquared:
		return fmt.Sprintf("%s (%s)", t.text(r.scale*distance), t.text(distance))
	case compare.Absolute, compare.DifferentPixels:
		return t.text(r.scale * distance)
	}
	return t.text(distance)
}

// channelNumbers has the number of each channel in ImageMagick.
var channelNumbers = map[string]int{"red": 0, "green": 1, "blue": 2, "gray": 0, "cyan": 0, "magenta": 1, "yellow": 2, "black": 3, "alpha": 4}

// channelNames returns the names of the channels of an image, for the details.
func channelNames(m *raster.Image) []string {
	names := []string{"red", "green", "blue"}
	switch m.Space {
	case raster.CMYK:
		names = []string{"cyan", "magenta", "yellow", "black"}
	case raster.GRAY, raster.LinearGRAY:
		names = []string{"gray"}
	}
	if m.Has(raster.Alpha) {
		names = append(names, "alpha")
	}
	return names
}

// channel returns the distance of a channel. ImageMagick stores the distances by the positions of the channels in a pixel, but reads them by
// the numbers of the channels. Thus the number for alpha is usually not correct. The port does the same.
//
// Parameters:
//   - m: the first image.
//   - r: the distances.
//   - number: the number of the channel in ImageMagick.
func (t *compareTool) channel(m *raster.Image, r compare.Result, number int) float64 {
	for i, c := range r.Channels {
		if m.Offset(c) == number {
			return r.Values[i]
		}
	}
	if t.metric.Likeness() && t.metric != compare.PeakSignalToNoise {
		return 0.5
	}
	return 0
}
