// Copyright (c) 2026 the go-widgets/svg authors. All rights reserved.
// Use of this source code is governed by a BSD-3-Clause license that can be
// found in the LICENSE file at the root of this repository.

// Package capture plays a scripted scenario against a painter-drawn scene and
// records every step as a frame of one animated, resolution-independent SVG
// (and, through the player page or the capture/webm subpackage, as an HTML page
// or a video of the same frames). It is the harness behind "agentscope capture":
// the scene and its steps are the caller's, the recording, the glyph outlines,
// the output formats and the safe file writing are here.
//
// A capture is deterministic: the same scene and steps give the same bytes on
// every machine, whatever its time zone (see Options.Zone). This package pulls
// in no video encoder; capture/webm holds that.
package capture

import (
	"fmt"
	"sync"
	"time"

	"github.com/go-widgets/painter"
	"github.com/go-widgets/painter/svgrec"
	"github.com/go-widgets/svg"
)

// DefaultSize is the captured window, in logical pixels, when none is given.
const DefaultSize = "1280x720"

// Scene is what a capture draws: a window that can paint itself, at its current
// state, onto any painter. The recorder it is handed also implements
// painter.FacePainter, so a scene that draws text through a face gets outlines.
type Scene interface {
	DrawTo(p painter.Painter)
}

// Step is one beat of a scenario: Do changes the state E the scene shows, then
// the scene is recorded and held for Hold.
type Step[E any] struct {
	Hold time.Duration
	Do   func(E)
}

// Options tune Run. The zero value is DefaultSize in UTC with no title.
type Options struct {
	// W and H are the window, in logical pixels, each MinSize to MaxSize. Both
	// zero means DefaultSize.
	W, H int
	// Title is the document's <title>.
	Title string
	// Zone is the location the process-wide time.Local is pinned to while the
	// steps run and the scene is drawn: a scene that writes times with
	// time.Local (or a library that does) then gives the same bytes on every
	// machine. nil means UTC. A live window never goes through Run and keeps
	// its own zone.
	Zone *time.Location
}

// Result is one recorded scenario.
type Result struct {
	SVG      []byte
	Frames   int           // frames recorded, one per step
	Duration time.Duration // the loop length
	Stats    svg.Stats     // the assembly: slots, pictures, shared subtrees, sizes
	Raster   int           // elements that embed a PNG; 0 means fully vector
	Doc      *svg.Document // the assembly, whose Frame(i) is the still of slot i
	Texts    []string      // every distinct string drawn: the outlines hide them from a text scan
	Observed []int         // what Run's observe returned after each step; nil without one
}

// The calls that fail only on a condition a validated capture never meets are
// package variables, so a test can make them fail and check that the failure
// reaches the caller instead of a panic or a half-written file.
var (
	newRecorder = svgrec.New
	recorderSVG = func(r *svgrec.Recorder) ([]byte, error) { return r.SVG() }
	assemble    = svg.Assemble
)

// zoneMu serialises Runs: each pins the process-wide time.Local.
var zoneMu sync.Mutex

// Size settles a window: both zero is DefaultSize, and each side must be within
// MinSize to MaxSize.
func Size(w, h int) (int, int, error) {
	if w == 0 && h == 0 {
		w, h, _ = ParseSize(DefaultSize)
	}
	if w < MinSize || w > MaxSize || h < MinSize || h > MaxSize {
		return 0, 0, fmt.Errorf("size %dx%d: each side %d to %d", w, h, MinSize, MaxSize)
	}
	return w, h, nil
}

// Run plays steps against the scene and state that setup returns: each step's Do
// runs, the scene is recorded as one frame with its text as glyph outlines, and
// the frame is held for the step's Hold. The frames are assembled into one
// animated SVG. o.W and o.H, settled by Size, are the window the scene must be
// built at. setup is called once, after the zone is pinned and the size
// validated, so a scene that reads time.Local while it is built is as
// reproducible as one that reads it while it draws. observe, when non-nil, is
// called after each Do and its value kept in Result.Observed (a language
// selector, a page number: whatever a caller wants to know about each frame).
// Run reads no clock, file or network.
func Run[E any](setup func() (Scene, E), steps []Step[E], o Options, observe func(E) int) (*Result, error) {
	w, h, err := Size(o.W, o.H)
	if err != nil {
		return nil, err
	}
	zone := o.Zone
	if zone == nil {
		zone = time.UTC
	}
	zoneMu.Lock()
	defer zoneMu.Unlock()
	saved := time.Local
	time.Local = zone
	defer func() { time.Local = saved }()
	scene, env := setup()

	src := newOutlines()
	var frames []svg.Frame
	var at time.Duration
	var seen []int
	raster := 0
	for i, st := range steps {
		st.Do(env)
		if observe != nil {
			seen = append(seen, observe(env))
		}
		rec, err := newRecorder(w, h)
		if err != nil {
			return nil, err
		}
		scene.DrawTo(&vecRecorder{Recorder: rec, src: src})
		b, err := recorderSVG(rec)
		if err != nil {
			return nil, fmt.Errorf("step %d: %w", i, err)
		}
		raster += rec.Stats().Raster
		frames = append(frames, svg.Frame{At: at, SVG: b})
		at += st.Hold
	}
	doc, err := assemble(frames, svg.Options{End: at, Title: o.Title, Responsive: true})
	if err != nil {
		return nil, err
	}
	return &Result{SVG: doc.SVG(), Frames: len(frames), Duration: doc.Duration(), Stats: doc.Stats(), Raster: raster, Doc: doc, Texts: src.Texts(), Observed: seen}, nil
}
