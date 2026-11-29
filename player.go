// Copyright (c) 2026 the go-widgets/svg authors. All rights reserved.
// Use of this source code is governed by a BSD-3-Clause license that can be
// found in the LICENSE file at the root of this repository.

package svg

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/base64"
	"encoding/xml"
	"errors"
	"fmt"
	"html"
	"io"
	"strings"
)

// ErrPlayer is returned by [Player] for a document it refuses to inline: not
// well-formed, not an svg root, or carrying anything that could run (a script,
// an event handler, a javascript: link, an embedded foreign document).
var ErrPlayer = errors.New("svg: document refused by the player")

// MaxPlayerBytes bounds the SVG [Player] inlines.
const MaxPlayerBytes = DefaultMaxBytes

// PlayerOptions tunes [Player]. The zero value is valid.
type PlayerOptions struct {
	// Title is the page title and the accessible name of the player; it falls
	// back to the document's own <title>, then to "Animation".
	Title string
	// Lang is the BCP 47 tag of the page chrome ("en" by default); only "en" and
	// "fr" have labels, any other value falls back to English.
	Lang string
}

//go:embed player.js
var playerJS string

//go:embed player.css
var playerCSS string

type playerLabels struct{ play, pause, seek, loop, elapsed, restart string }

var playerEN = playerLabels{"Play", "Pause", "Seek", "Loop", "Elapsed time", "Restart"}
var playerFR = playerLabels{"Lecture", "Pause", "Position", "Boucle", "Temps écoulé", "Recommencer"}

// refusedElements can run code, navigate or load a foreign document; SMIL
// elements can rewrite any attribute, including href, after the check.
var refusedElements = map[string]bool{
	"script": true, "foreignobject": true, "iframe": true, "object": true, "embed": true,
	"a": true, "animate": true, "set": true, "animatetransform": true, "animatemotion": true,
	"handler": true, "listener": true, "link": true, "meta": true, "base": true,
}

// Player returns ONE self-contained HTML page that plays the animated SVG with a
// play/pause button, a seek bar, the elapsed and total time, a loop switch,
// Space to toggle and the arrow keys to step by 5 s. The SVG itself stays
// script-free: the page drives its CSS animations through the Web Animations API.
//
// The page loads nothing: its Content-Security-Policy admits the one script and
// the styles by SHA-256 and nothing else (no network, no frames, no forms). A
// fragment #t=<ms> opens the page at that time, and #t=<ms>&pause holds it there.
//
// The SVG is refused with [ErrPlayer] when it is not well-formed XML, is not
// rooted at <svg>, has a DOCTYPE or an entity, an element that can run code or
// load a document, an on* attribute, or a href that is not a fragment or a data:
// image. Responsive documents ([Options.Responsive]) fill the page; others keep
// their own size.
func Player(doc []byte, o PlayerOptions) ([]byte, error) {
	if len(doc) > MaxPlayerBytes {
		return nil, fmt.Errorf("%w: %d bytes", ErrPlayer, len(doc))
	}
	styles, title, body, err := checkPlayerSVG(doc)
	if err != nil {
		return nil, err
	}
	if o.Title != "" {
		title = o.Title
	}
	if title == "" {
		title = "Animation"
	}
	if !validText(title) {
		return nil, fmt.Errorf("%w: title", ErrOptions)
	}
	l, lang := playerEN, "en"
	if o.Lang == "fr" {
		l, lang = playerFR, "fr"
	}
	sum := func(s string) string {
		h := sha256.Sum256([]byte(s))
		return "'sha256-" + base64.StdEncoding.EncodeToString(h[:]) + "'"
	}
	js := strings.NewReplacer(
		"%PLAY%", jsString(l.play), "%PAUSE%", jsString(l.pause), "%RESTART%", jsString(l.restart),
	).Replace(playerJS)
	hashes := []string{sum(playerCSS)}
	for _, s := range styles {
		hashes = append(hashes, sum(s))
	}
	var b bytes.Buffer
	e := html.EscapeString
	b.WriteString("<!doctype html>\n<html lang=\"" + lang + "\">\n<head>\n<meta charset=\"utf-8\">\n")
	b.WriteString(`<meta http-equiv="Content-Security-Policy" content="default-src 'none'; script-src ` + sum(js) +
		`; style-src ` + strings.Join(hashes, " ") + `; img-src data:; base-uri 'none'; form-action 'none'">` + "\n")
	b.WriteString(`<meta name="viewport" content="width=device-width, initial-scale=1">` + "\n")
	b.WriteString("<title>" + e(title) + "</title>\n<style>" + playerCSS + "</style>\n</head>\n<body>\n")
	b.WriteString(`<main id="pl-stage" aria-label="` + e(title) + `">` + "\n")
	b.Write(body)
	b.WriteString("\n</main>\n<div id=\"pl-bar\" role=\"group\" aria-label=\"" + e(title) + "\">\n")
	b.WriteString(`<button id="pl-play" type="button" aria-label="` + e(l.pause) + `">` + e(l.pause) + "</button>\n")
	b.WriteString(`<input id="pl-seek" type="range" min="0" max="1" step="1" value="0" aria-label="` + e(l.seek) + `">` + "\n")
	b.WriteString(`<output id="pl-time" aria-label="` + e(l.elapsed) + `">0:00 / 0:00</output>` + "\n")
	b.WriteString(`<label><input id="pl-loop" type="checkbox" checked> ` + e(l.loop) + "</label>\n</div>\n")
	b.WriteString("<script>" + js + "</script>\n</body>\n</html>\n")
	return b.Bytes(), nil
}

// jsString quotes s as a JavaScript string literal (no </script> can appear: the
// labels are fixed).
func jsString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r < 0x20 || r == '<' || r == '>' || r == '&' || r == 0x2028 || r == 0x2029:
			fmt.Fprintf(&b, `\u%04x`, r)
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// checkPlayerSVG validates doc and returns the text of its <style> elements
// (for the CSP hashes), its own <title> and the markup to inline.
func checkPlayerSVG(doc []byte) (styles []string, title string, body []byte, err error) {
	bad := func(f string, a ...any) ([]string, string, []byte, error) {
		return nil, "", nil, fmt.Errorf("%w: "+f, append([]any{ErrPlayer}, a...)...)
	}
	// A leading XML declaration is dropped: HTML has none.
	body = bytes.TrimSpace(doc)
	if bytes.HasPrefix(body, []byte("<?xml")) {
		// Unterminated: left in place, the decoder refuses the processing instruction.
		if _, rest, found := bytes.Cut(body, []byte("?>")); found {
			body = bytes.TrimSpace(rest)
		}
	}
	if bytes.Contains(body, []byte("<![CDATA[")) || bytes.Contains(body, []byte("<!--")) {
		return bad("CDATA and comments are not inlined")
	}
	d := xml.NewDecoder(bytes.NewReader(body))
	d.Strict = true
	depth, root, inStyle, inTitle := 0, false, false, false
	var cur strings.Builder
	for range len(body) + 1 { // a token takes at least one byte: the loop is bounded
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return bad("%v", e)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			n := strings.ToLower(t.Name.Local)
			if depth == 0 {
				if root || n != "svg" {
					return bad("root is <%s>", t.Name.Local)
				}
				root = true
			}
			if refusedElements[n] {
				return bad("element <%s>", t.Name.Local)
			}
			for _, a := range t.Attr {
				an := strings.ToLower(a.Name.Local)
				if strings.HasPrefix(an, "on") {
					return bad("attribute %s", a.Name.Local)
				}
				if an == "href" {
					v := strings.ToLower(strings.TrimSpace(a.Value))
					if !strings.HasPrefix(v, "#") && !strings.HasPrefix(v, "data:image/") {
						return bad("href %q", a.Value)
					}
				}
			}
			if depth == 1 && n == "title" && title == "" {
				inTitle = true
			}
			if n == "style" {
				inStyle = true
				cur.Reset()
			}
			depth++
		case xml.EndElement:
			depth--
			if inStyle && strings.EqualFold(t.Name.Local, "style") {
				styles = append(styles, cur.String())
				inStyle = false
			}
			inTitle = false
		case xml.CharData:
			if inStyle {
				cur.Write(t)
			}
			if inTitle {
				title += string(t)
			}
		case xml.Directive:
			return bad("DOCTYPE or entity")
		case xml.ProcInst:
			return bad("processing instruction")
		}
	}
	if !root || depth != 0 {
		return bad("no <svg> root")
	}
	return styles, title, body, nil
}
