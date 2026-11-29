// Copyright (c) 2026 the go-widgets/svg authors. All rights reserved.
// Use of this source code is governed by a BSD-3-Clause license that can be
// found in the LICENSE file at the root of this repository.

package capture

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/go-widgets/svg"
)

// Format names.
const (
	FormatSVG  = "svg"
	FormatWebM = "webm"
	FormatHTML = "html"
)

// ResolveFormat settles the output format from --format and the --out path. An
// empty format is inferred from the extension (.svg, .webm or .html) and is svg when the
// path has neither; a named format must not contradict a known extension.
func ResolveFormat(format, out string) (string, error) {
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(out), "."))
	fromExt := ""
	if ext == FormatSVG || ext == FormatWebM || ext == FormatHTML {
		fromExt = ext
	}
	switch format = strings.ToLower(format); format {
	case "":
		if fromExt != "" {
			return fromExt, nil
		}
		return FormatSVG, nil
	case FormatSVG, FormatWebM, FormatHTML:
		if fromExt != "" && fromExt != format {
			return "", fmt.Errorf("--format %s contradicts the .%s extension of --out %q", format, fromExt, truncate(out, 80))
		}
		return format, nil
	}
	return "", fmt.Errorf("--format %q: want svg, webm or html", truncate(format, 40))
}

// playerPage is a variable so a test can make the wrapping fail.
var playerPage = svg.Player

// HTML wraps a recording in the self-contained player page of this module: the
// same SVG, inlined, with play/pause, a seek bar and the keyboard controls. lang
// is the page chrome's language ("en" or "fr").
func HTML(r *Result, title, lang string) ([]byte, error) {
	return playerPage(r.SVG, svg.PlayerOptions{Title: title, Lang: lang})
}
