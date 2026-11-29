// Copyright (c) 2026 the go-widgets/svg authors. All rights reserved.
// Use of this source code is governed by a BSD-3-Clause license that can be
// found in the LICENSE file at the root of this repository.

package svg

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// fiveSeconds is a five-picture animation, one picture per second.
func fiveSeconds(t *testing.T, o Options) []byte {
	t.Helper()
	cols := []string{"#ff0000", "#00ff00", "#0000ff", "#ffff00", "#00ffff"}
	var fr []Frame
	for i, c := range cols {
		fr = append(fr, at(i*1000, `<rect x="0" y="0" width="10" height="10" fill="`+c+`"/>`))
	}
	o.End = 5 * time.Second
	o.Title = "five"
	b, err := Animate(fr, o)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestResponsiveRootCarriesTheViewBoxOnly(t *testing.T) {
	b := fiveSeconds(t, Options{Responsive: true})
	root := string(b[:bytes.IndexByte(b, '\n')])
	if root != `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 10 10">` {
		t.Errorf("root %q", root)
	}
	fixed := fiveSeconds(t, Options{Width: 20})
	if !bytes.HasPrefix(fixed, []byte(`<svg xmlns="http://www.w3.org/2000/svg" width="20" height="20" viewBox="0 0 10 10">`)) {
		t.Errorf("fixed root %q", fixed[:100])
	}
	for _, o := range []Options{{Responsive: true, Width: 5}, {Responsive: true, Height: 5}} {
		if _, err := Animate([]Frame{at(0, redR)}, o); !errors.Is(err, ErrOptions) {
			t.Errorf("%+v: %v", o, err)
		}
	}
}

func TestPlayerPage(t *testing.T) {
	b := fiveSeconds(t, Options{Responsive: true})
	p, err := Player(b, PlayerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	s := string(p)
	for _, want := range []string{
		"<!doctype html>", `<html lang="en">`, "<title>five</title>", `id="pl-play"`, `id="pl-seek"`, `type="range"`,
		`id="pl-time"`, `id="pl-loop" type="checkbox" checked`, "<svg xmlns=", "Content-Security-Policy",
		"getAnimations", "ArrowLeft", `"Pause"`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q", want)
		}
	}
	// Nothing is loaded: no URL scheme but the SVG namespace.
	for _, bad := range []string{"http://", "https://", "src=", "@import", "url(", "fetch(", "XMLHttpRequest"} {
		rest := strings.ReplaceAll(s, "http://www.w3.org/2000/svg", "")
		if strings.Contains(rest, bad) {
			t.Errorf("the page reaches for %q", bad)
		}
	}
	if !strings.Contains(s, "default-src 'none'") || strings.Contains(s, "unsafe-") {
		t.Error("CSP must be default-src 'none' with no unsafe-*")
	}
	// Every inline script and style is admitted by its hash.
	csp := regexp.MustCompile(`content="(default-src[^"]*)"`).FindStringSubmatch(s)[1]
	for _, re := range []string{`(?s)<script>(.*?)</script>`, `(?s)<style>(.*?)</style>`} {
		ms := regexp.MustCompile(re).FindAllStringSubmatch(s, -1)
		if len(ms) == 0 {
			t.Errorf("no match for %s", re)
		}
		for _, m := range ms {
			h := sha256.Sum256([]byte(m[1]))
			if !strings.Contains(csp, "'sha256-"+base64.StdEncoding.EncodeToString(h[:])+"'") {
				t.Errorf("%s: element not admitted by the CSP", re)
			}
		}
	}
	if q, err := Player(b, PlayerOptions{}); err != nil || !bytes.Equal(p, q) {
		t.Error("not deterministic")
	}
	fr, err := Player(b, PlayerOptions{Lang: "fr", Title: "Cinq <secondes> & plus"})
	if err != nil || !strings.Contains(string(fr), `<html lang="fr">`) || !strings.Contains(string(fr), "Cinq &lt;secondes&gt; &amp; plus") || !strings.Contains(string(fr), "Lecture") {
		t.Errorf("fr: %v", err)
	}
}

func TestPlayerRefusesWhatCouldRun(t *testing.T) {
	ok := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 1 1"><rect width="1" height="1"/></svg>`
	if _, err := Player([]byte(`<?xml version="1.0"?>`+ok), PlayerOptions{}); err != nil {
		t.Fatalf("a plain svg with a declaration: %v", err)
	}
	cases := map[string]string{
		"script":        `<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`,
		"script caps":   `<svg xmlns="http://www.w3.org/2000/svg"><SCRIPT>x</SCRIPT></svg>`,
		"handler":       `<svg xmlns="http://www.w3.org/2000/svg" onload="x()"></svg>`,
		"handler inner": `<svg xmlns="http://www.w3.org/2000/svg"><rect onclick="x()"/></svg>`,
		"foreignObject": `<svg xmlns="http://www.w3.org/2000/svg"><foreignObject/></svg>`,
		"link":          `<svg xmlns="http://www.w3.org/2000/svg"><a href="javascript:x()"><rect/></a></svg>`,
		"use js":        `<svg xmlns="http://www.w3.org/2000/svg"><use href="javascript:x()"/></svg>`,
		"use remote":    `<svg xmlns="http://www.w3.org/2000/svg"><use href="https://e.example/x.svg#a"/></svg>`,
		"smil set":      `<svg xmlns="http://www.w3.org/2000/svg"><use id="u" href="#a"><set attributeName="href" to="javascript:x()"/></use></svg>`,
		"doctype":       `<!DOCTYPE svg [<!ENTITY x "y">]>` + ok,
		"cdata":         `<svg xmlns="http://www.w3.org/2000/svg"><style><![CDATA[a{}]]></style></svg>`,
		"comment":       `<svg xmlns="http://www.w3.org/2000/svg"><!-- x --></svg>`,
		"not svg":       `<html xmlns="http://www.w3.org/1999/xhtml"/>`,
		"two roots":     ok + ok,
		"broken":        `<svg xmlns="http://www.w3.org/2000/svg"><g></svg>`,
		"empty":         ``,
		"trailing junk": ok + `<`,
		"open decl":     `<?xml version="1.0" ` + ok,
		"pi":            `<svg xmlns="http://www.w3.org/2000/svg"><?php x ?></svg>`,
	}
	for name, in := range cases {
		if _, err := Player([]byte(in), PlayerOptions{}); !errors.Is(err, ErrPlayer) {
			t.Errorf("%s: err %v", name, err)
		}
	}
	if _, err := Player([]byte(ok), PlayerOptions{Title: "bad\x00"}); !errors.Is(err, ErrOptions) {
		t.Errorf("title: %v", err)
	}
	// A valid document one byte over the bound: only the bound refuses it.
	big := append([]byte(ok), bytes.Repeat([]byte(" "), MaxPlayerBytes+1-len(ok))...)
	if _, err := Player(big, PlayerOptions{}); !errors.Is(err, ErrPlayer) || !strings.Contains(err.Error(), "bytes") {
		t.Errorf("size: %v", err)
	}
	if _, err := Player(big[:MaxPlayerBytes], PlayerOptions{}); err != nil {
		t.Errorf("at the bound: %v", err)
	}
}

func FuzzPlayer(f *testing.F) {
	f.Add([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><g class="f a0"/></svg>`))
	f.Add([]byte(`<svg><script>x</script></svg>`))
	f.Fuzz(func(t *testing.T, in []byte) {
		p, err := Player(in, PlayerOptions{})
		if err != nil {
			return
		}
		// An accepted page never carries a script but its own.
		if n := strings.Count(strings.ToLower(string(p)), "<script"); n != 1 {
			t.Fatalf("%d script elements", n)
		}
	})
}

// chrome finds a headless-capable browser, or skips.
func chrome(t *testing.T) string {
	t.Helper()
	for _, c := range []string{os.Getenv("CHROME"),
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome", "google-chrome", "chromium", "chrome"} {
		if c == "" {
			continue
		}
		if p, err := exec.LookPath(c); err == nil {
			return p
		}
	}
	t.Skip("no Chrome or Chromium: set CHROME to run the headless player tests")
	return ""
}

// dump loads the page at fragment in headless Chrome, lets budget of virtual
// time pass, and returns the body's data attributes.
func dump(t *testing.T, bin, page, fragment string, budget time.Duration) map[string]string {
	t.Helper()
	var out []byte
	var err error
	for try := 0; try < 4; try++ { // a headless start sometimes dies on a loaded machine
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		cmd := exec.CommandContext(ctx, bin, "--headless=new", "--disable-gpu", "--no-sandbox", "--user-data-dir="+t.TempDir(),
			"--virtual-time-budget="+itoa(int(budget.Milliseconds())), "--dump-dom", (&url.URL{Scheme: "file", Path: page}).String()+fragment)
		out, err = cmd.Output()
		cancel()
		if err == nil {
			break
		}
	}
	if err != nil {
		t.Fatalf("chrome: %v", err)
	}
	m := regexp.MustCompile(`<body([^>]*)>`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("no body in %q", out)
	}
	got := map[string]string{}
	for _, kv := range regexp.MustCompile(`data-(\w+)="([^"]*)"`).FindAllSubmatch(m[1], -1) {
		got[string(kv[1])] = string(kv[2])
	}
	return got
}

// TestPlayerSeekShowsTheFrameAtT and its pause twin run in headless Chrome: after
// a seek to t the visible picture is the one recorded at t, and a paused player
// holds it while time passes.
func TestPlayerSeekShowsTheFrameAtT(t *testing.T) {
	bin := chrome(t)
	p, err := Player(fiveSeconds(t, Options{Responsive: true}), PlayerOptions{})
	if err != nil {
		t.Fatal(err)
	}
	dir, err := os.UserConfigDir() // durable and outside any repository
	if err != nil {
		t.Skip(err)
	}
	dir = filepath.Join(dir, "go-widgets-svg-test")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.CreateTemp(dir, "player-*.html") // unique: runs may overlap
	if err != nil {
		t.Fatal(err)
	}
	defer os.Remove(f.Name())
	page := f.Name()
	if _, err := f.Write(p); err != nil {
		t.Fatal(err)
	}
	f.Close()
	for _, c := range []struct {
		ms   string
		want string // index of the visible picture
	}{{"500", "0"}, {"1500", "1"}, {"2500", "2"}, {"3999", "3"}, {"4500", "4"}} {
		got := dump(t, bin, page, "#t="+c.ms+"&pause", 3*time.Second)
		if got["visible"] != c.want || got["t"] != c.ms || got["playing"] != "0" {
			t.Errorf("seek %s ms and pause, 3 s later: %v, want picture %s at %s paused", c.ms, got, c.want, c.ms)
		}
	}
	// Left unpaused it reports playing (headless virtual time does not advance
	// the animation timeline, so the clock itself cannot be asserted here).
	if got := dump(t, bin, page, "#t=500", time.Second); got["playing"] != "1" {
		t.Errorf("an unpaused player must be playing: %v", got)
	}
}

func TestJSStringEscapes(t *testing.T) {
	ls := string(rune(0x2028))
	bs := string(rune(0x5c)) // the editor of this file rewrites a written
	want := `"a\"b\\c` + bs + "u003c/script" + bs + "u003e" + bs + "u2028é\""
	if got := jsString("a\"b\\c</script>" + ls + "é"); got != want {
		t.Errorf("%q", got)
	}
}

func TestUseHoldsNothing(t *testing.T) {
	if _, err := Animate([]Frame{at(0, `<use href="#a"><rect x="0" y="0" width="1" height="1"/></use>`)}, Options{}); !errors.Is(err, ErrFrame) {
		t.Errorf("a <use> with a child: %v", err)
	}
}
