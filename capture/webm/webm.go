// Copyright (c) 2026 the go-widgets/svg authors. All rights reserved.
// Use of this source code is governed by a BSD-3-Clause license that can be
// found in the LICENSE file at the root of this repository.

// Package webm encodes a capture.Result as a VP8 WebM video of the same frames.
// It is a separate package so that a user of capture who only wants SVG or HTML
// does not compile the encoder or the rasteriser.
package webm

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"io"
	"time"

	"github.com/go-avkit/avkit/vp8enc"
	gfxsvg "github.com/go-gfx/gfx/svg"
	"github.com/go-widgets/svg"
	"github.com/go-widgets/svg/capture"
)

// The WebM encoder settings. CPUUsed 4 is avkit's slow, sharp preset (the default
// 5 costs about 5 dB), right for UI text; the frames are few and the encode is
// bounded by Quality, a constant quantizer, so the file size follows the content.
const (
	// FPS is the nominal frame rate. Timestamps come from the scenario's own
	// holds; this only sizes the last frame's duration.
	FPS = 25
	// CPUUsed is the encoder speed preset.
	CPUUsed = 4
	// DefaultQuality is the VP8 quantizer index held: 1 (best) to 63 (worst).
	DefaultQuality = 10
	// MinQuality and MaxQuality bound the quality: avkit's vp8enc takes
	// 1 to 63 (the bitstream's own quantizer index is 7 bits, RFC 6386 section 9.6).
	MinQuality, MaxQuality = 1, 63
)

// CheckQuality refuses a quality outside 1 to 63 (0 is the default). Any size is
// taken: avkit's vp8enc pads the planes to whole macroblocks itself (v0.20.2).
func CheckQuality(quality int) error {
	if quality != 0 && (quality < MinQuality || quality > MaxQuality) {
		return fmt.Errorf("--quality %d: want %d to %d", quality, MinQuality, MaxQuality)
	}
	return nil
}

// Rasterizer paints a still frame with go-gfx/gfx/svg, at one pixel per user
// unit: the frames are the SVG's own, there is no second drawing path.
type Rasterizer struct{}

// Rasterize implements svg.Rasterizer.
func (Rasterizer) Rasterize(doc []byte, w, h int) (*image.NRGBA, error) {
	res, err := gfxsvg.Rasterize(string(doc), gfxsvg.Options{
		Scale: 1, Ink: color.RGBA{A: 255}, Paper: color.RGBA{R: 255, G: 255, B: 255, A: 255},
		// The frames are the caller's own, not a stranger's upload: a 720p
		// frame is many small layered boxes, past the default budget of 64 full
		// surfaces. The budget stays finite.
		MaxWork: 1 << 30,
	})
	if err != nil {
		return nil, err
	}
	if res.Image.W != w || res.Image.H != h {
		return nil, fmt.Errorf("frame rasterised at %dx%d, want %dx%d", res.Image.W, res.Image.H, w, h)
	}
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	copy(img.Pix, res.Image.Pix)
	return img, nil
}

// sink adapts avkit's encoder to svg.VideoEncoder. Each slot's frame is shown
// for the slot's duration; one copy of the last frame closes the file, at the end
// of the loop, so the last slot keeps its whole duration.
type sink struct {
	enc     *vp8enc.Encoder
	quality int
	pts     time.Duration
	last    *image.NRGBA
}

var newVP8 = vp8enc.New

func (s *sink) Open(w io.Writer, width, height int) error {
	enc, err := newVP8(w, vp8enc.Options{
		Width: width, Height: height, FPS: FPS, Quality: s.quality,
		CPUUsed: CPUUsed, ScreenContent: true, Buffered: true,
	})
	s.enc = enc
	return err
}

func (s *sink) WriteFrame(img *image.NRGBA, d time.Duration) error {
	if err := s.enc.AddFrame(img, s.pts); err != nil {
		return err
	}
	s.pts += d
	s.last = img
	return nil
}

func (s *sink) Close() error {
	if s.enc == nil {
		return nil
	}
	var err error
	if s.last != nil {
		err = s.enc.AddFrame(s.last, s.pts)
	}
	if cerr := s.enc.Close(); err == nil {
		err = cerr
	}
	return err
}

// Encode rasterises the frames of r at w x h and encodes them as a VP8 WebM.
// quality 0 means DefaultQuality; w and h are the size r was recorded at.
func Encode(r *capture.Result, w, h, quality int) ([]byte, error) {
	if err := CheckQuality(quality); err != nil {
		return nil, err
	}
	if quality == 0 {
		quality = DefaultQuality
	}
	return encode(r.Doc, w, h, quality, Rasterizer{})
}

func encode(doc *svg.Document, w, h, quality int, ras svg.Rasterizer) ([]byte, error) {
	var buf bytes.Buffer
	if err := doc.Video(&buf, w, h, ras, &sink{quality: quality}); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
