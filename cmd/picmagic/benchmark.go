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

// Changed: ported to Go from MagickCommandGenesis of MagickWand/mogrify.c in ImageMagick 7.1.2-39.

package main

import (
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/avsuite-go/picturemagic/command"
	"github.com/avsuite-go/picturemagic/internal/number"
)

// benchmark has the options that do a full command line many times and measure the time.
type benchmark struct {
	iterations int           // The option "-bench". The value 1 does the command line one time, without a measurement.
	concurrent bool          // The option "-concurrent": does the command lines at the same time.
	limit      time.Duration // The option "-duration": no command line starts after this time. The value 0 is for no limit.
}

// findBenchmark reads the options from a command line. They can be at all positions before the last argument.
//
// Parameters:
//   - args: the arguments after the name of the program.
func findBenchmark(args []string) benchmark {
	b := benchmark{iterations: 1}
	for i := 0; i < len(args)-1; i++ {
		switch strings.ToLower(args[i]) {
		case "-bench":
			i++
			b.iterations = max(command.ParseInteger(args[i]), 0)
		case "-concurrent":
			b.concurrent = true
		case "-duration":
			i++
			seconds, _ := number.Parse(args[i])
			b.limit = time.Duration(max(seconds, 0) * float64(time.Second))
		}
	}
	return b
}

// run does the command line with 1 processor, then with 2 processors, and so on. It writes one line for each number of processors.
//
// Parameters:
//   - s: a session with the security rules. The other sessions use the same rules and limits.
//   - work: does the command line in a new session.
func (b benchmark) run(s *command.Session, work func(*command.Session) error) error {
	threads := runtime.GOMAXPROCS(0)
	defer runtime.GOMAXPROCS(threads)
	var serial float64
	for n := 1; n <= threads; n++ {
		runtime.GOMAXPROCS(n)
		begin := time.Now()
		if err := b.repeat(s, begin, work); err != nil {
			return err
		}
		seconds, efficiency := time.Since(begin).Seconds(), 1.0
		if n == 1 {
			serial = seconds
		} else {
			// This is the formula of ImageMagick. The value is 0.5 if more processors do not decrease the time.
			part := serial / (serial + seconds)
			efficiency = (part + (1-part)/float64(n) - 1/float64(n)) / (1 - 1/float64(n))
		}
		fmt.Fprintf(s.Stderr, "  Performance[%d]: %di %.3fips %.6fe %d:%06.3f\n", n, b.iterations, float64(b.iterations)/seconds, efficiency,
			int(seconds)/60, seconds-float64(int(seconds)/60*60))
	}
	return nil
}

// repeat does the command line for one number of processors.
//
// Parameters:
//   - s: the session with the rules, the limits and the streams.
//   - begin: the start of the measurement.
//   - work: does the command line in a new session.
func (b benchmark) repeat(s *command.Session, begin time.Time, work func(*command.Session) error) error {
	once := func() error {
		if b.limit > 0 && time.Since(begin) > b.limit {
			return nil
		}
		next := command.NewSession(s.Stdin, s.Stdout, s.Stderr)
		next.Policy, next.Resources = s.Policy, s.Resources
		return work(next)
	}
	if !b.concurrent {
		for range b.iterations {
			if err := once(); err != nil {
				return err
			}
		}
		return nil
	}
	results := make(chan error, runtime.GOMAXPROCS(0))
	jobs := make(chan struct{})
	for range cap(results) {
		go func() {
			var err error
			for range jobs {
				if err == nil {
					err = once()
				}
			}
			results <- err
		}()
	}
	for range b.iterations {
		jobs <- struct{}{}
	}
	close(jobs)
	var first error
	for range cap(results) {
		if err := <-results; first == nil {
			first = err
		}
	}
	return first
}
