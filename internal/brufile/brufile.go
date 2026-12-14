// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

// Package brufile reads and edits Bruno request files (`.bru`, docs/27
// 10.2): the Focus API panel shows a request of the project's collection
// and writes the human's edit back. Only the parts the panel edits are
// touched (the method and URL, the headers, the body and the assertions);
// every other block (auth, scripts, tests, docs, vars) keeps its text, so
// the file stays a Bruno file the desktop app opens.
//
// A .bru file is a list of blocks: `name {` ... `}` (a dictionary of
// `key: value` lines, `~key` disabled; or raw text for bodies, scripts,
// tests and docs) and `name [` ... `]` (a list). Block contents are indented
// by two spaces. The package depends on the standard library only.
package brufile

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Methods are the HTTP request blocks Bruno knows.
var Methods = []string{"get", "post", "put", "patch", "delete", "options", "head"}

// BodyModes are the body kinds the panel edits as text; "none" has no block.
var BodyModes = []string{"none", "json", "text", "xml"}

// Limits of an edit.
const (
	MaxURL     = 2000
	MaxHeaders = 50
	MaxAsserts = 50
	MaxBody    = 256 << 10
	MaxField   = 2000
)

// ErrInvalid: the file or the edit is not a request the panel can handle.
var ErrInvalid = errors.New("brufile: not a valid request")

// Pair is one line of a dictionary block.
type Pair struct {
	Name    string `json:"name"`
	Value   string `json:"value"`
	Enabled bool   `json:"enabled"`
}

// Request is what the panel shows and edits of a request file.
type Request struct {
	Name     string
	Seq      int
	Method   string // one of Methods
	URL      string
	BodyMode string // one of BodyModes, or another mode the panel shows read-only
	Body     string
	Headers  []Pair
	Asserts  []Pair
	Docs     string
}

type block struct {
	name  string
	list  bool     // `name [` ... `]`
	lines []string // the contents without the two-space indent
}

var headerRe = regexp.MustCompile(`^([a-z][a-z0-9:_-]*)\s*([{\[])\s*$`)

func parseBlocks(text string) ([]block, error) {
	var out []block
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		l := lines[i]
		if strings.TrimSpace(l) == "" {
			continue
		}
		m := headerRe.FindStringSubmatch(l)
		if m == nil {
			return nil, fmt.Errorf("%w: line %d is not a block start", ErrInvalid, i+1)
		}
		b := block{name: m[1], list: m[2] == "["}
		end := "}"
		if b.list {
			end = "]"
		}
		closed := false
		for i++; i < len(lines); i++ {
			if lines[i] == end {
				closed = true
				break
			}
			b.lines = append(b.lines, strings.TrimPrefix(lines[i], "  "))
		}
		if !closed {
			return nil, fmt.Errorf("%w: the block %s is not closed", ErrInvalid, b.name)
		}
		out = append(out, b)
	}
	return out, nil
}

func dict(b block) []Pair {
	var out []Pair
	for _, l := range b.lines {
		l = strings.TrimSpace(l)
		if l == "" {
			continue
		}
		enabled := !strings.HasPrefix(l, "~")
		l = strings.TrimPrefix(l, "~")
		name, value, _ := strings.Cut(l, ":")
		out = append(out, Pair{Name: strings.TrimSpace(name), Value: strings.TrimSpace(value), Enabled: enabled})
	}
	return out
}

func text(b block) string {
	return strings.TrimRight(strings.Join(b.lines, "\n"), "\n")
}

func lookup(ps []Pair, name string) string {
	for _, p := range ps {
		if p.Name == name {
			return p.Value
		}
	}
	return ""
}

// Parse reads a request file.
func Parse(src string) (Request, error) {
	blocks, err := parseBlocks(src)
	if err != nil {
		return Request{}, err
	}
	var r Request
	for _, b := range blocks {
		switch {
		case b.name == "meta":
			m := dict(b)
			r.Name = lookup(m, "name")
			r.Seq, _ = strconv.Atoi(lookup(m, "seq"))
		case slices.Contains(Methods, b.name):
			m := dict(b)
			r.Method, r.URL, r.BodyMode = b.name, lookup(m, "url"), lookup(m, "body")
		case b.name == "headers":
			r.Headers = dict(b)
		case b.name == "assert":
			r.Asserts = dict(b)
		case b.name == "docs":
			r.Docs = text(b)
		}
	}
	if r.Method == "" {
		return Request{}, fmt.Errorf("%w: no HTTP method block", ErrInvalid)
	}
	if r.BodyMode == "" {
		r.BodyMode = "none"
	}
	for _, b := range blocks {
		if b.name == "body:"+r.BodyMode {
			r.Body = text(b)
		}
	}
	if r.Headers == nil {
		r.Headers = []Pair{}
	}
	if r.Asserts == nil {
		r.Asserts = []Pair{}
	}
	return r, nil
}

// Edit is the human's change: the method and URL, the body and its mode,
// the headers and the assertions.
type Edit struct {
	Method   string
	URL      string
	BodyMode string
	Body     string
	Headers  []Pair
	Asserts  []Pair
}

func oneLine(s string, max int) bool {
	return !strings.ContainsAny(s, "\r\n") && utf8.RuneCountInString(s) <= max && utf8.ValidString(s)
}

func validPairs(ps []Pair, max int) bool {
	if len(ps) > max {
		return false
	}
	for _, p := range ps {
		n := strings.TrimSpace(p.Name)
		if n == "" || strings.HasPrefix(n, "~") || strings.Contains(n, ":") || !oneLine(n, MaxField) || !oneLine(p.Value, MaxField) {
			return false
		}
	}
	return true
}

// Valid reports whether the edit fits a request file.
func (e Edit) Valid() bool {
	return slices.Contains(Methods, e.Method) && slices.Contains(BodyModes, e.BodyMode) && strings.TrimSpace(e.URL) != "" &&
		oneLine(e.URL, MaxURL) && len(e.Body) <= MaxBody && utf8.ValidString(e.Body) &&
		(e.BodyMode != "none" || e.Body == "") && validPairs(e.Headers, MaxHeaders) && validPairs(e.Asserts, MaxAsserts)
}

func dictBlock(name string, ps []Pair) block {
	b := block{name: name}
	for _, p := range ps {
		prefix := ""
		if !p.Enabled {
			prefix = "~"
		}
		b.lines = append(b.lines, prefix+strings.TrimSpace(p.Name)+": "+p.Value)
	}
	return b
}

// Apply writes the edit into the request file src: the method block keeps
// its other keys (auth, …), the headers, body and assert blocks are
// replaced (dropped when empty), everything else stays as it was.
func Apply(src string, e Edit) (string, error) {
	if !e.Valid() {
		return "", ErrInvalid
	}
	blocks, err := parseBlocks(src)
	if err != nil {
		return "", err
	}
	methodAt := slices.IndexFunc(blocks, func(b block) bool { return slices.Contains(Methods, b.name) })
	if methodAt < 0 {
		return "", fmt.Errorf("%w: no HTTP method block", ErrInvalid)
	}
	// The method block: url and body set, the other keys kept in place.
	old := dict(blocks[methodAt])
	var keys []Pair
	seen := map[string]bool{}
	for _, p := range old {
		switch p.Name {
		case "url":
			p.Value, p.Enabled = e.URL, true
		case "body":
			p.Value, p.Enabled = e.BodyMode, true
		}
		seen[p.Name] = true
		keys = append(keys, p)
	}
	if !seen["url"] {
		keys = append([]Pair{{Name: "url", Value: e.URL, Enabled: true}}, keys...)
	}
	if !seen["body"] {
		keys = append(keys, Pair{Name: "body", Value: e.BodyMode, Enabled: true})
	}
	method := dictBlock(e.Method, keys)

	var out []block
	placed := false
	place := func() {
		out = append(out, method)
		if len(e.Headers) > 0 {
			out = append(out, dictBlock("headers", e.Headers))
		}
		if e.BodyMode != "none" {
			body := block{name: "body:" + e.BodyMode}
			if e.Body != "" {
				body.lines = strings.Split(strings.TrimRight(e.Body, "\n"), "\n")
			}
			out = append(out, body)
		}
		if len(e.Asserts) > 0 {
			out = append(out, dictBlock("assert", e.Asserts))
		}
		placed = true
	}
	for i, b := range blocks {
		switch {
		case i == methodAt:
			place()
		case b.name == "headers" || b.name == "assert" || isTextBody(b.name):
			// replaced next to the method block
		default:
			out = append(out, b)
		}
	}
	if !placed {
		place()
	}
	return render(out), nil
}

// New writes a new request file: its meta block (name, type http, seq) and
// the edit. The name is one line, as in Bruno's own files.
func New(name string, seq int, e Edit) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || !oneLine(name, MaxField) || seq < 1 || !e.Valid() {
		return "", ErrInvalid
	}
	meta := dictBlock("meta", []Pair{
		{Name: "name", Value: name, Enabled: true},
		{Name: "type", Value: "http", Enabled: true},
		{Name: "seq", Value: strconv.Itoa(seq), Enabled: true},
	})
	method := dictBlock(e.Method, []Pair{{Name: "url", Value: e.URL, Enabled: true}, {Name: "body", Value: e.BodyMode, Enabled: true}, {Name: "auth", Value: "none", Enabled: true}})
	return Apply(render([]block{meta, method}), e)
}

// isTextBody: the body blocks the panel edits; a form or multipart body of
// another mode stays as it is.
func isTextBody(name string) bool {
	mode, ok := strings.CutPrefix(name, "body:")
	return ok && slices.Contains(BodyModes, mode)
}

func render(blocks []block) string {
	var sb strings.Builder
	for i, b := range blocks {
		if i > 0 {
			sb.WriteString("\n")
		}
		open, end := " {", "}"
		if b.list {
			open, end = " [", "]"
		}
		sb.WriteString(b.name + open + "\n")
		for _, l := range b.lines {
			if l == "" {
				sb.WriteString("\n")
				continue
			}
			sb.WriteString("  " + l + "\n")
		}
		sb.WriteString(end + "\n")
	}
	return sb.String()
}

// Env is a collection environment (`environments/<name>.bru`): its plain
// variables, and the names of its secret ones (their values are never in
// the repository, 10.2).
type Env struct {
	Vars    []Pair
	Secrets []string
}

// ParseEnv reads an environment file.
func ParseEnv(src string) (Env, error) {
	blocks, err := parseBlocks(src)
	if err != nil {
		return Env{}, err
	}
	env := Env{Vars: []Pair{}, Secrets: []string{}}
	for _, b := range blocks {
		switch {
		case b.name == "vars" && !b.list:
			env.Vars = dict(b)
		case b.name == "vars:secret" && b.list:
			for _, l := range b.lines {
				for _, n := range strings.Split(l, ",") {
					if n = strings.TrimSpace(n); n != "" {
						env.Secrets = append(env.Secrets, strings.TrimPrefix(n, "~"))
					}
				}
			}
		}
	}
	return env, nil
}
