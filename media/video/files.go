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

// Changed: ported to Go from coders/video.c in ImageMagick 7.1.2-39.

package video

import (
	"errors"
	"io"

	"github.com/avsuite-go/ffmpeg/avformat"
)

// destination receives the output of a job.
type destination interface {
	avformat.Resource
	// onError sets the function that stops the job after the first error of the destination.
	onError(stop func())
	// failure returns the first error of the destination.
	failure() error
}

// sticky keeps the first error, and stops the job. The destinations contain it.
type sticky struct {
	stop func()
	err  error
}

// onError implements [destination].
func (s *sticky) onError(stop func()) { s.stop = stop }

// failure implements [destination].
func (s *sticky) failure() error { return s.err }

// fail keeps an error if it is the first one, and returns the first one.
func (s *sticky) fail(err error) error {
	if s.err == nil && err != nil {
		s.err = err
		s.stop()
	}
	return s.err
}

// memory is a file in memory that a writer of FFmpeg can change at each position.
type memory struct {
	sticky
	data     []byte
	position int64
}

// Read implements [avformat.Resource]. Some writers read a part again, to move it.
func (m *memory) Read(p []byte) (int, error) {
	if m.position >= int64(len(m.data)) {
		return 0, io.EOF
	}
	n := copy(p, m.data[m.position:])
	m.position += int64(n)
	return n, nil
}

// Write implements [avformat.Resource].
func (m *memory) Write(p []byte) (int, error) {
	if gap := m.position - int64(len(m.data)); gap > 0 {
		m.data = append(m.data, make([]byte, gap)...)
	}
	n := copy(m.data[m.position:], p)
	m.data = append(m.data, p[n:]...)
	m.position += int64(len(p))
	return len(p), nil
}

// Seek implements [avformat.Resource].
func (m *memory) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case io.SeekCurrent:
		offset += m.position
	case io.SeekEnd:
		offset += int64(len(m.data))
	}
	if offset < 0 {
		return m.position, errors.ErrUnsupported
	}
	m.position = offset
	return offset, nil
}

// Close implements [avformat.Resource].
func (*memory) Close() error { return nil }

// Seekable implements [avformat.Resource].
func (*memory) Seekable() bool { return true }

// Size implements [avformat.Resource].
func (m *memory) Size() int64 { return int64(len(m.data)) }
