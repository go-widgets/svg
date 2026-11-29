// Copyright (c) 2026 the go-widgets/svg authors. All rights reserved.
// Use of this source code is governed by a BSD-3-Clause license that can be
// found in the LICENSE file at the root of this repository.

package webm

import (
	"bytes"
	"errors"
	"image"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/go-avkit/avkit/container"
	"github.com/go-avkit/avkit/vp8enc"
	"github.com/go-opentype/fonts/goregular"
	"github.com/go-widgets/painter"
	"github.com/go-widgets/svg/capture"
)

type face struct{}

func (face) FontData() []byte { return goregular.TTF }
func (face) SizePx() int      { return 20 }
func (face) Ascent() int      { return 20 }

type scene struct{ n *int }

func (s scene) DrawTo(p painter.Painter) {
	p.FillRect(painter.Rect{X: 0, Y: 0, W: 640, H: 384}, painter.RGBA{R: 240, G: 240, B: 240, A: 255})
	p.FillRect(painter.Rect{X: 20, Y: 20, W: 100 + *s.n*60, H: 40}, painter.RGBA{R: 200, A: 255})
	if fp, ok := p.(painter.FacePainter); ok {
		fp.TextFace(20, 100, "Hello, world", face{}, painter.RGBA{A: 255})
	}
}

func record(t *testing.T, w, h int) *capture.Result {
	t.Helper()
	var steps []capture.Step[*int]
	for i := 0; i < 4; i++ {
		steps = append(steps, capture.Step[*int]{Hold: 500 * time.Millisecond, Do: func(p *int) { *p++ }})
	}
	r, err := capture.Run(func() (capture.Scene, *int) {
		n := 0
		return scene{&n}, &n
	}, steps, capture.Options{W: w, H: h}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestEncodeProducesAWebMOfTheWindow(t *testing.T) {
	for _, sz := range [][2]int{{640, 384}, {640, 360}} {
		r := record(t, sz[0], sz[1])
		b, err := Encode(r, sz[0], sz[1], 0)
		if err != nil {
			t.Fatal(err)
		}
		rd, err := container.NewReader(b)
		if err != nil {
			t.Fatal(err)
		}
		vt := rd.File().VideoTracks()
		if len(vt) != 1 {
			t.Fatalf("%d video tracks", len(vt))
		}
		cfg, err := rd.TrackConfig(vt[0].ID)
		if err != nil || cfg.Width != sz[0] || cfg.Height != sz[1] {
			t.Errorf("track %+v, %v", cfg, err)
		}
		ss, err := rd.Samples(vt[0].ID)
		if err != nil || len(ss) < r.Frames {
			t.Errorf("%d samples for %d frames, %v", len(ss), r.Frames, err)
		}
	}
}

func TestEncodeIsDeterministic(t *testing.T) {
	r := record(t, 640, 384)
	a, err := Encode(r, 640, 384, 0)
	if err != nil {
		t.Fatal(err)
	}
	b, err := Encode(r, 640, 384, DefaultQuality)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(a, b) {
		t.Error("quality 0 is not DefaultQuality, or the encoder is not deterministic")
	}
}

func TestCheckQuality(t *testing.T) {
	for _, c := range []struct {
		q   int
		err string
	}{
		{0, ""},
		{64, "--quality 64"},
		{-1, "--quality -1"},
		{1, ""},
		{63, ""},
	} {
		err := CheckQuality(c.q)
		if c.err == "" && err != nil || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("CheckQuality(%d) = %v, want %q", c.q, err, c.err)
		}
	}
	if _, err := Encode(record(t, 640, 384), 640, 384, 99); err == nil || !strings.Contains(err.Error(), "--quality 99") {
		t.Error("quality 99 accepted")
	}
}

type failRas struct{}

func (failRas) Rasterize([]byte, int, int) (*image.NRGBA, error) { return nil, errors.New("boom") }

func TestFailuresReachTheCaller(t *testing.T) {
	r := record(t, 640, 384)
	if _, err := encode(r.Doc, 640, 384, 10, failRas{}); err == nil || !strings.Contains(err.Error(), "boom") {
		t.Errorf("rasteriser failure: %v", err)
	}
	old := newVP8
	defer func() { newVP8 = old }()
	newVP8 = func(io.Writer, vp8enc.Options) (*vp8enc.Encoder, error) { return nil, errors.New("no encoder") }
	if _, err := encode(r.Doc, 640, 384, 10, Rasterizer{}); err == nil || !strings.Contains(err.Error(), "no encoder") {
		t.Errorf("encoder failure: %v", err)
	}
	newVP8 = old
	if _, err := (Rasterizer{}).Rasterize([]byte("<svg"), 640, 384); err == nil {
		t.Error("a broken document rasterised")
	}
	if _, err := (Rasterizer{}).Rasterize([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="10" height="10"/>`), 640, 384); err == nil || !strings.Contains(err.Error(), "want 640x384") {
		t.Errorf("a wrong-sized frame: %v", err)
	}
}

func TestSinkRefusesAWrongSizedFrame(t *testing.T) {
	s := &sink{quality: 10}
	var buf bytes.Buffer
	if err := s.Open(&buf, 64, 64); err != nil {
		t.Fatal(err)
	}
	if err := s.WriteFrame(image.NewNRGBA(image.Rect(0, 0, 32, 32)), time.Second); err == nil {
		t.Error("a 32x32 frame in a 64x64 file accepted")
	}
	if err := s.Close(); err != nil {
		t.Error(err)
	}
}

func TestSinkClosesWithoutOpening(t *testing.T) {
	if err := (&sink{}).Close(); err != nil {
		t.Error(err)
	}
}
