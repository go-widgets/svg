// Copyright (c) 2026 the go-widgets/svg authors. All rights reserved.
// Use of this source code is governed by a BSD-3-Clause license that can be
// found in the LICENSE file at the root of this repository.

package capture

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-opentype/fonts/goregular"
	"github.com/go-widgets/painter"
	"github.com/go-widgets/painter/svgrec"
	"github.com/go-widgets/svg"
)

type goFace struct{ px int }

func (goFace) FontData() []byte { return goregular.TTF }
func (f goFace) SizePx() int    { return f.px }
func (f goFace) Ascent() int    { return f.px }

// clockScene draws a counter and the time of day in time.Local, the way a UI
// that labels a chart does.
type clockScene struct{ env *clockEnv }

type clockEnv struct {
	n    int
	lang int
}

func (s clockScene) DrawTo(p painter.Painter) {
	p.FillRect(painter.Rect{X: 0, Y: 0, W: 100 + s.env.n*10, H: 20}, painter.RGBA{R: 200, A: 255})
	label := time.Unix(1_700_000_000, 0).Format("15:04 MST")
	if fp, ok := p.(painter.FacePainter); ok {
		fp.TextFace(10, 30, label, goFace{16}, painter.RGBA{A: 255})
		fp.TextFace(10, 60, "Hello, world", goFace{16}, painter.RGBA{A: 255})
	}
}

func newClock() (Scene, *clockEnv) {
	env := &clockEnv{}
	return clockScene{env}, env
}

func steps() []Step[*clockEnv] {
	var out []Step[*clockEnv]
	for i := 0; i < 3; i++ {
		out = append(out, Step[*clockEnv]{Hold: time.Second, Do: func(e *clockEnv) { e.n++ }})
	}
	return out
}

func run(t *testing.T, o Options) *Result {
	t.Helper()
	r, err := Run(newClock, steps(), o, func(e *clockEnv) int { return e.n })
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestRunRecordsOneFramePerStep(t *testing.T) {
	r := run(t, Options{W: 640, H: 384, Title: "toy"})
	if r.Frames != 3 || r.Duration != 3*time.Second {
		t.Errorf("%d frames, %v", r.Frames, r.Duration)
	}
	if got := r.Observed; len(got) != 3 || got[0] != 1 || got[2] != 3 {
		t.Errorf("observed %v", got)
	}
	if !bytes.Contains(r.SVG, []byte("<title>toy</title>")) {
		t.Error("no title")
	}
	if r.Raster != 0 {
		t.Errorf("%d raster elements", r.Raster)
	}
	found := false
	for _, s := range r.Texts {
		if s == "Hello, world" {
			found = true
		}
	}
	if !found {
		t.Errorf("texts %q", r.Texts)
	}
}

func TestRunIsDeterministicAndDefaultsTheWindow(t *testing.T) {
	a, b := run(t, Options{}), run(t, Options{})
	if !bytes.Equal(a.SVG, b.SVG) {
		t.Error("two runs differ")
	}
	c := run(t, Options{W: 1280, H: 720})
	if !bytes.Equal(a.SVG, c.SVG) {
		t.Error("the zero size is not DefaultSize")
	}
}

func TestRunDoesNotDependOnTheMachineZone(t *testing.T) {
	saved := time.Local
	defer func() { time.Local = saved }()
	var first []byte
	for _, z := range []*time.Location{time.UTC, time.FixedZone("CET", 3600), time.FixedZone("PST", -8*3600)} {
		time.Local = z
		got := run(t, Options{}).SVG
		if first == nil {
			first = got
		} else if !bytes.Equal(first, got) {
			t.Errorf("zone %v changes the bytes", z)
		}
		if time.Local != z {
			t.Error("time.Local not restored")
		}
	}
}

func TestRunZoneOptionMovesTheLabels(t *testing.T) {
	a := run(t, Options{})
	b := run(t, Options{Zone: time.FixedZone("CET", 3600)})
	if bytes.Equal(a.SVG, b.SVG) {
		t.Error("an explicit zone changed nothing")
	}
}

func TestRunRefusesABadSize(t *testing.T) {
	for _, o := range []Options{{W: 100, H: 100}, {W: 5000, H: 400}, {W: 640}} {
		built := false
		_, err := Run(func() (Scene, *clockEnv) { built = true; return newClock() }, nil, o, nil)
		if err == nil || built {
			t.Errorf("%+v accepted", o)
		}
	}
}

func TestRunReportsAFailingPartInsteadOfPanicking(t *testing.T) {
	boom := errors.New("boom")
	defer func(a func(int, int) (*svgrec.Recorder, error), b func(*svgrec.Recorder) ([]byte, error), c func([]svg.Frame, svg.Options) (*svg.Document, error)) {
		newRecorder, recorderSVG, assemble = a, b, c
	}(newRecorder, recorderSVG, assemble)
	for name, set := range map[string]func(){
		"recorder": func() { newRecorder = func(int, int) (*svgrec.Recorder, error) { return nil, boom } },
		"svg":      func() { recorderSVG = func(*svgrec.Recorder) ([]byte, error) { return nil, boom } },
		"assemble": func() { assemble = func([]svg.Frame, svg.Options) (*svg.Document, error) { return nil, boom } },
	} {
		newRecorder, recorderSVG, assemble = svgrec.New, func(r *svgrec.Recorder) ([]byte, error) { return r.SVG() }, svg.Assemble
		set()
		r, err := Run(newClock, steps(), Options{}, nil)
		if r != nil || err == nil || !strings.Contains(err.Error(), "boom") {
			t.Errorf("%s: %v %v", name, r, err)
		}
	}
}

func TestHTMLWrapsThePlayerAndReportsFailure(t *testing.T) {
	r := run(t, Options{Title: "toy"})
	page, err := HTML(r, "toy", "fr")
	if err != nil || !bytes.Contains(page, []byte("<svg")) {
		t.Fatalf("%v", err)
	}
	old := playerPage
	defer func() { playerPage = old }()
	playerPage = func([]byte, svg.PlayerOptions) ([]byte, error) { return nil, errors.New("boom") }
	if _, err := HTML(r, "toy", "en"); err == nil {
		t.Error("failure swallowed")
	}
}

func TestParseSize(t *testing.T) {
	for _, c := range []struct {
		in   string
		w, h int
		ok   bool
	}{
		{"1280x720", 1280, 720, true},
		{"320x320", 320, 320, true},
		{"4096x4096", 4096, 4096, true},
		{"319x720", 0, 0, false},
		{"1280x319", 0, 0, false},
		{"4097x720", 0, 0, false},
		{"1280x4097", 0, 0, false},
		{"1280", 0, 0, false},
		{"", 0, 0, false},
		{"axb", 0, 0, false},
		{"1280xb", 0, 0, false},
		{"-1280x720", 0, 0, false},
		{"1280x720x3", 0, 0, false},
		{"99999999999999999999x720", 0, 0, false},
		{strings.Repeat("9", 200) + "x" + strings.Repeat("9", 200), 0, 0, false},
	} {
		w, h, err := ParseSize(c.in)
		if (err == nil) != c.ok || w != c.w || h != c.h {
			t.Errorf("ParseSize(%.30q) = %d, %d, %v", c.in, w, h, err)
		}
	}
}

func FuzzParseSize(f *testing.F) {
	for _, s := range []string{"1280x720", "", "x", "320x4096", "-1x-1", "1e3x1e3", "０x０"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		w, h, err := ParseSize(s)
		if err != nil {
			if w != 0 || h != 0 {
				t.Fatalf("error with a size: %d %d", w, h)
			}
			if len(err.Error()) > 500 { // 40 runes, each quoted as up to 10 bytes
				t.Fatalf("an unbounded error of %d bytes", len(err.Error()))
			}
			return
		}
		if w < MinSize || w > MaxSize || h < MinSize || h > MaxSize {
			t.Fatalf("%q gave %dx%d, outside the bounds", s, w, h)
		}
	})
}

func TestResolveFormat(t *testing.T) {
	for _, c := range []struct{ format, out, want, err string }{
		{"", "", "svg", ""},
		{"", "a.svg", "svg", ""},
		{"", "a.WEBM", "webm", ""},
		{"", "a.bin", "svg", ""},
		{"webm", "", "webm", ""},
		{"webm", "a.bin", "webm", ""},
		{"WebM", "a.webm", "webm", ""},
		{"svg", "a.webm", "", "contradicts"},
		{"webm", "dir.svg/a.svg", "", "contradicts"},
		{"gif", "", "", "want svg, webm or html"},
		{"", "a.HTML", "html", ""},
		{"html", "a.bin", "html", ""},
		{"html", "a.svg", "", "contradicts"},
	} {
		got, err := ResolveFormat(c.format, c.out)
		if c.err == "" && (err != nil || got != c.want) || c.err != "" && (err == nil || !strings.Contains(err.Error(), c.err)) {
			t.Errorf("ResolveFormat(%q, %q) = %q, %v; want %q %q", c.format, c.out, got, err, c.want, c.err)
		}
	}
}

func FuzzResolveFormat(f *testing.F) {
	f.Add("", "a.svg")
	f.Add("webm", "x.webm")
	f.Add("svg", "x.webm")
	f.Add("\x00", "..")
	f.Fuzz(func(t *testing.T, format, out string) {
		got, err := ResolveFormat(format, out)
		if err != nil {
			if len(err.Error()) > 1000 { // 80 runes, each quoted as up to 10 bytes

				t.Fatalf("an unbounded error of %d bytes", len(err.Error()))
			}
			return
		}
		if got != FormatSVG && got != FormatWebM && got != FormatHTML {
			t.Fatalf("format %q", got)
		}
		if ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(out), ".")); (ext == "svg" || ext == "webm" || ext == "html") && ext != got {
			t.Fatalf("%q resolved to %s against the .%s extension", out, got, ext)
		}
	})
}

func TestInsideGitTreeReportsAnUnresolvablePath(t *testing.T) {
	defer func(a func(string) (string, error)) { absPath = a }(absPath)
	absPath = func(string) (string, error) { return "", errors.New("no cwd") }
	if in, err := InsideGitTree("x"); in || err == nil {
		t.Errorf("%v %v", in, err)
	}
	err := WriteFile(filepath.Join(t.TempDir(), "x.svg"), []byte("x"))
	if err == nil || !strings.Contains(err.Error(), "cannot tell") {
		t.Errorf("a capture was written to an unresolvable path: %v", err)
	}
}

func TestInsideGitTree(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "repo", ".git"), 0o755)
	os.MkdirAll(filepath.Join(root, "plain"), 0o755)
	for p, want := range map[string]bool{
		filepath.Join(root, "repo", "a.svg"):                true,
		filepath.Join(root, "repo", "sub", "deep", "a.svg"): true,
		filepath.Join(root, "plain", "a.svg"):               false,
	} {
		if got, err := InsideGitTree(p); err != nil || got != want {
			t.Errorf("InsideGitTree(%q) = %v, %v", p, got, err)
		}
	}
	if _, err := InsideGitTree("relative/not/there.svg"); err != nil {
		t.Error(err)
	}
}

func TestWriteFileRefusesAGitTreeAndCreatesDirectories(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "repo", ".git"), 0o755)
	if err := WriteFile(filepath.Join(root, "repo", "x.svg"), []byte("x")); err == nil || !strings.Contains(err.Error(), "refusing") {
		t.Fatalf("err = %v", err)
	} else if strings.Contains(err.Error(), "<nil>") {
		t.Fatalf("the refusal formats a nil error: %q", err)
	}
	if _, err := os.Stat(filepath.Join(root, "repo", "x.svg")); err == nil {
		t.Fatal("a capture was written inside a git work tree")
	}
	out := filepath.Join(root, "a", "b", "x.svg")
	if err := WriteFile(out, []byte("data")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(out); string(b) != "data" {
		t.Error("the file is not the data")
	}
	file := filepath.Join(root, "afile")
	os.WriteFile(file, nil, 0o644)
	if err := WriteFile(filepath.Join(file, "x.svg"), []byte("x")); err == nil || strings.Contains(err.Error(), "refusing") {
		t.Errorf("a path under a file: %v", err)
	}
}

func TestDefaultOutDirIsUnderTheConfigDirectory(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg"))
	d, err := DefaultOutDir("app")
	if err != nil || !strings.HasPrefix(d, home) || filepath.Base(d) != "captures" || filepath.Base(filepath.Dir(d)) != "app" {
		t.Fatalf("%q %v", d, err)
	}
	if in, _ := InsideGitTree(filepath.Join(d, "x.svg")); in {
		t.Error("the default directory is inside a git work tree")
	}
}

func TestDefaultOutDirWithoutAHome(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("XDG_CONFIG_HOME", "")
	_, want := os.UserConfigDir()
	if want == nil {
		t.Skip("this platform has a config directory without HOME")
	}
	if d, err := DefaultOutDir("app"); err == nil || d != "" {
		t.Errorf("%q, %v", d, err)
	}
}

func TestSizeBounds(t *testing.T) {
	for _, c := range []struct {
		w, h int
		ok   bool
	}{
		{0, 0, true},
		{MinSize, MinSize, true},
		{MaxSize, MaxSize, true},
		{MinSize - 1, MinSize, false},
		{MinSize, MinSize - 1, false},
		{MaxSize + 1, MinSize, false},
		{MinSize, MaxSize + 1, false},
		{640, 0, false},
	} {
		w, h, err := Size(c.w, c.h)
		if (err == nil) != c.ok || (!c.ok && (w != 0 || h != 0)) {
			t.Errorf("Size(%d, %d) = %d, %d, %v", c.w, c.h, w, h, err)
		}
	}
	if w, h, _ := Size(0, 0); w != 1280 || h != 720 {
		t.Errorf("default %dx%d", w, h)
	}
}

func TestRunDoesNothingWhenTheSizeIsRefused(t *testing.T) {
	called := false
	_, err := Run(newClock, []Step[*clockEnv]{{Hold: time.Second, Do: func(*clockEnv) { called = true }}}, Options{W: 100, H: 100}, nil)
	if err == nil || !strings.Contains(err.Error(), "size 100x100") || called {
		t.Errorf("%v, step ran: %v", err, called)
	}
}

func TestRunNamesTheFailingStep(t *testing.T) {
	defer func(b func(*svgrec.Recorder) ([]byte, error)) { recorderSVG = b }(recorderSVG)
	recorderSVG = func(*svgrec.Recorder) ([]byte, error) { return nil, errors.New("boom") }
	_, err := Run(newClock, steps(), Options{}, nil)
	if err == nil || !strings.HasPrefix(err.Error(), "step 0: ") {
		t.Errorf("%v", err)
	}
}

func TestTruncateKeepsExactlyNRunes(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{"", ""}, {"abc", "abc"}, {"abcd", "abcd"}, {"abcde", "abcd..."}, {"éééée", "éééé..."},
	} {
		if got := truncate(c.in, 4); got != c.want {
			t.Errorf("truncate(%q, 4) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestWriteFileNamesAFailedMkdir(t *testing.T) {
	file := filepath.Join(t.TempDir(), "afile")
	os.WriteFile(file, nil, 0o644)
	if err := WriteFile(filepath.Join(file, "x.svg"), []byte("x")); err == nil || !strings.Contains(err.Error(), "mkdir") {
		t.Errorf("%v", err)
	}
}

func TestRunBuildsTheSceneInTheZone(t *testing.T) {
	cet := time.FixedZone("CET", 3600)
	var seen *time.Location
	_, err := Run(func() (Scene, *clockEnv) { seen = time.Local; return newClock() }, steps(), Options{Zone: cet}, nil)
	if err != nil || seen != cet {
		t.Errorf("setup saw %v, %v", seen, err)
	}
	saved := time.Local
	if _, err := Run(func() (Scene, *clockEnv) { seen = time.Local; return newClock() }, steps(), Options{}, nil); err != nil || seen != time.UTC || time.Local != saved {
		t.Errorf("default zone: setup saw %v, %v", seen, err)
	}
}
