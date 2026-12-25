// Package selfupdate checks and installs stable lazyclash client releases.
package selfupdate

import (
	"cmp"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode"

	"github.com/charmbracelet/x/ansi"

	"github.com/nelvko/lazyclash/internal/download"
	"github.com/nelvko/lazyclash/internal/version"
)

const (
	endpoint     = "https://api.github.com/repos/" + version.Repository + "/releases/latest"
	releasePage  = version.ProjectURL + "/releases/tag/"
	checkTimeout = 8 * time.Second
	maxResponse  = 1 << 20
	maxNoteLines = 8
	maxNoteRunes = 560
)

type Status string

const (
	Unavailable     Status = "unavailable"
	NoStableRelease Status = "no-stable-release"
	RateLimited     Status = "rate-limited"
	Malformed       Status = "malformed"
	NotComparable   Status = "incomparable"
	Current         Status = "current"
	Ahead           Status = "ahead"
	Newer           Status = "available"
)

type Result struct {
	Status         Status `json:"status"`
	CurrentVersion string `json:"installedVersion"`
	Latest         string `json:"latestVersion,omitempty"`
	Notes          string `json:"notes,omitempty"`
	URL            string `json:"url,omitempty"`
	Source         string `json:"source"`
	Command        string `json:"command,omitempty"`
	Mirror         string `json:"mirror,omitempty"` // Origin only, for the upgrade confirmation.
	CanInstall     bool   `json:"canInstall"`

	notesZH, notesEN string
}

// Check uses the selected download route for public release metadata only.
// Links shown to the user always point to the official GitHub release.
func Check(ctx context.Context, current string, cfg download.Config) Result {
	if !version.IsStable(current) {
		return Result{Status: NotComparable}
	}
	source, err := cfg.URL(endpoint)
	if err != nil {
		return Result{Status: Unavailable}
	}
	client, err := download.NewClient(cfg, checkTimeout)
	if err != nil {
		return Result{Status: Unavailable}
	}
	defer client.CloseIdleConnections()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return check(ctx, current, source, client)
}

func check(ctx context.Context, current, source string, client *http.Client) Result {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, source, nil)
	if err != nil {
		return Result{Status: Unavailable}
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "lazyclash")
	resp, err := client.Do(req)
	if err != nil {
		return Result{Status: Unavailable}
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusNotFound:
		// A mirror may not support the releases API at all.
		if source != endpoint {
			return Result{Status: Unavailable}
		}
		return Result{Status: NoStableRelease}
	case http.StatusTooManyRequests:
		return Result{Status: RateLimited}
	case http.StatusForbidden:
		if resp.Header.Get("X-RateLimit-Remaining") == "0" || resp.Header.Get("Retry-After") != "" {
			return Result{Status: RateLimited}
		}
		return Result{Status: Unavailable}
	case http.StatusOK:
	default:
		return Result{Status: Unavailable}
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil {
		return Result{Status: Unavailable}
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Body       string `json:"body"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if len(body) > maxResponse || json.Unmarshal(body, &release) != nil || release.Draft || release.Prerelease {
		return Result{Status: Malformed}
	}
	switch compareStable(current, release.Tag) {
	case NotComparable:
		return Result{Status: Malformed}
	case Newer:
		r := Result{Status: Newer, Latest: release.Tag, URL: releasePage + url.PathEscape(release.Tag)}
		r.SetNotes(release.Body)
		return r
	case Ahead:
		return Result{Status: Ahead, Latest: release.Tag}
	default:
		return Result{Status: Current, Latest: release.Tag}
	}
}

func compareStable(current, latest string) Status {
	order, ok := version.CompareStable(current, latest)
	switch {
	case !ok:
		return NotComparable
	case order < 0:
		return Newer
	case order > 0:
		return Ahead
	default:
		return Current
	}
}

// SetNotes cleans the release once, then limits each translation independently.
// Notes keeps the original bilingual preview for the CLI JSON output.
func (r *Result) SetNotes(body string) {
	body = ansi.Strip(strings.ReplaceAll(body, "\r\n", "\n"))
	body = strings.Map(func(r rune) rune {
		switch {
		case r == '\t':
			return ' '
		case r == '\n':
			return r
		case unicode.IsControl(r), unicode.Is(unicode.Cf, r):
			return -1
		case unicode.IsSpace(r):
			return ' '
		}
		return r
	}, body)
	r.Notes = shortNotes(body)
	r.notesZH, r.notesEN = splitNotes(body)
}

// NotesFor falls back to the published text for single-language releases.
func (r Result) NotesFor(language string) string {
	// A result decoded from JSON only carries the public preview.
	if r.notesZH == "" && r.notesEN == "" && r.Notes != "" {
		r.SetNotes(r.Notes)
	}
	switch language {
	case "zh-Hans":
		return cmp.Or(r.notesZH, r.notesEN)
	case "en":
		return cmp.Or(r.notesEN, r.notesZH)
	}
	return r.Notes
}

// Older releases use translated headings or lists. Only start a new language
// at those boundaries so commands, links and examples stay with their text.
func splitNotes(body string) (string, string) {
	var zh, en strings.Builder
	target := &en
	selectLanguage := func(text string) {
		// Be conservative about switching to English. List items can also
		// contain bare links, shell commands and inline code.
		if strings.ContainsFunc(text, func(r rune) bool { return unicode.Is(unicode.Han, r) }) {
			target = &zh
		} else if len(text) > 0 && text[0] >= 'A' && text[0] <= 'Z' {
			target = &en
		}
	}
	var explicit, headed bool
	var fence string
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		switch {
		case fence != "":
			if line == fence {
				fence = ""
			}
		case strings.HasPrefix(line, "```"), strings.HasPrefix(line, "~~~"):
			fence = line[:3]
		case strings.HasPrefix(line, "#"):
			switch strings.ToLower(strings.Trim(line, "# ")) {
			case "中文", "简体中文", "zh-hans":
				target, explicit = &zh, true
				continue
			case "english", "en":
				target, explicit = &en, true
				continue
			}
			if !explicit {
				headed = true
				selectLanguage(strings.TrimLeft(line, "# "))
			}
		case explicit || headed:
			// Keep the whole section, including mixed-language list items.
		case strings.HasPrefix(line, "- "), strings.HasPrefix(line, "* "):
			selectLanguage(strings.TrimSpace(line[2:]))
		case zh.Len() == 0 && en.Len() == 0:
			selectLanguage(line)
		}
		target.WriteString(line)
		target.WriteByte('\n')
	}
	return shortNotes(zh.String()), shortNotes(en.String())
}

func shortNotes(body string) string {
	lines := make([]string, 0, maxNoteLines)
	count := 0
	for line := range strings.SplitSeq(body, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if len(lines) == maxNoteLines {
			return strings.Join(lines, "\n") + "…"
		}
		for i := range line {
			if count == maxNoteRunes {
				lines = append(lines, strings.TrimRightFunc(line[:i], unicode.IsSpace)+"…")
				return strings.Join(lines, "\n")
			}
			count++
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}
