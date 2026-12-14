// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package brufile

import (
	"errors"
	"strings"
	"testing"
)

const sample = `meta {
  name: Save a result
  type: http
  seq: 3
}

post {
  url: {{baseUrl}}/api/results
  body: json
  auth: bearer
}

auth:bearer {
  token: {{token}}
}

headers {
  Accept: application/json
  ~X-Debug: 1
}

body:json {
  {
    "quiz": 1,

    "score": 7
  }
}

assert {
  res.status: eq 201
}

tests {
  test("has an id", function() {
    expect(res.body.id).to.be.a("number");
  });
}

docs {
  Saves one result.
}
`

func TestParse(t *testing.T) {
	r, err := Parse(sample)
	if err != nil {
		t.Fatal(err)
	}
	if r.Name != "Save a result" || r.Seq != 3 || r.Method != "post" || r.URL != "{{baseUrl}}/api/results" || r.BodyMode != "json" {
		t.Fatalf("request: %+v", r)
	}
	if len(r.Headers) != 2 || r.Headers[1] != (Pair{Name: "X-Debug", Value: "1"}) || !r.Headers[0].Enabled {
		t.Fatalf("headers: %+v", r.Headers)
	}
	if r.Body != "{\n  \"quiz\": 1,\n\n  \"score\": 7\n}" || r.Docs != "Saves one result." {
		t.Fatalf("body/docs: %q %q", r.Body, r.Docs)
	}
	if len(r.Asserts) != 1 || r.Asserts[0].Name != "res.status" || r.Asserts[0].Value != "eq 201" {
		t.Fatalf("asserts: %+v", r.Asserts)
	}
	for _, bad := range []string{"", "meta {\n  name: x\n}\n", "post {\n  url: x\n", "not a block\n"} {
		if _, err := Parse(bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%q: %v", bad, err)
		}
	}
}

// An edit touches the method, URL, headers, body and assertions; the auth,
// tests and docs blocks keep their text, and the result parses back.
func TestApply(t *testing.T) {
	e := Edit{Method: "put", URL: "{{baseUrl}}/api/results/1", BodyMode: "json", Body: "{\n  \"score\": 9\n}",
		Headers: []Pair{{Name: "Accept", Value: "application/json", Enabled: true}},
		Asserts: []Pair{{Name: "res.status", Value: "eq 200", Enabled: true}, {Name: "res.body.score", Value: "eq 9"}}}
	out, err := Apply(sample, e)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Parse(out)
	if err != nil {
		t.Fatalf("the edit does not parse: %v\n%s", err, out)
	}
	if r.Method != "put" || r.URL != e.URL || r.Body != e.Body || len(r.Headers) != 1 || len(r.Asserts) != 2 || r.Asserts[1].Enabled || r.Name != "Save a result" {
		t.Fatalf("after the edit: %+v\n%s", r, out)
	}
	for _, keep := range []string{"  auth: bearer\n", "auth:bearer {\n  token: {{token}}\n}", `    expect(res.body.id).to.be.a("number");`, "docs {\n  Saves one result.\n}"} {
		if !strings.Contains(out, keep) {
			t.Fatalf("lost %q:\n%s", keep, out)
		}
	}
	if strings.Contains(out, "post {") || strings.Contains(out, "X-Debug") {
		t.Fatalf("the old method or header stayed:\n%s", out)
	}
	// No body and no headers: their blocks go.
	out, err = Apply(sample, Edit{Method: "get", URL: "/x", BodyMode: "none"})
	if err != nil || strings.Contains(out, "body:json") || strings.Contains(out, "headers {") || strings.Contains(out, "assert {") ||
		!strings.Contains(out, "  body: none\n") {
		t.Fatalf("an empty edit: %v\n%s", err, out)
	}
	for name, bad := range map[string]Edit{
		"a method Bruno has not":   {Method: "trace", URL: "/", BodyMode: "none"},
		"a URL on two lines":       {Method: "get", URL: "/a\n/b", BodyMode: "none"},
		"a header with a colon":    {Method: "get", URL: "/", BodyMode: "none", Headers: []Pair{{Name: "A:B", Value: "1"}}},
		"a body without a mode":    {Method: "get", URL: "/", BodyMode: "none", Body: "x"},
		"a mode the panel lacks":   {Method: "post", URL: "/", BodyMode: "multipartForm"},
		"a header value two lines": {Method: "get", URL: "/", BodyMode: "none", Headers: []Pair{{Name: "A", Value: "1\n2"}}},
	} {
		if _, err := Apply(sample, bad); !errors.Is(err, ErrInvalid) {
			t.Fatalf("%s: %v", name, err)
		}
	}
}

func TestParseEnv(t *testing.T) {
	env, err := ParseEnv("vars {\n  baseUrl: http://localhost:8080\n  ~old: x\n}\n\nvars:secret [\n  token,\n  password\n]\n")
	if err != nil || len(env.Vars) != 2 || env.Vars[0].Value != "http://localhost:8080" || env.Vars[1].Enabled ||
		len(env.Secrets) != 2 || env.Secrets[1] != "password" {
		t.Fatalf("env: %+v %v", env, err)
	}
}

func TestNew(t *testing.T) {
	e := Edit{Method: "put", URL: "{{baseUrl}}/api/items/1", BodyMode: "json", Body: "{\n  \"a\": 1\n}",
		Headers: []Pair{{Name: "Accept", Value: "application/json", Enabled: true}},
		Asserts: []Pair{{Name: "res.status", Value: "eq 200", Enabled: true}}}
	src, err := New("Update an item", 4, e)
	if err != nil {
		t.Fatal(err)
	}
	r, err := Parse(src)
	if err != nil {
		t.Fatalf("parse %q: %v", src, err)
	}
	if r.Name != "Update an item" || r.Seq != 4 || r.Method != "put" || r.URL != e.URL || r.BodyMode != "json" || r.Body != e.Body ||
		len(r.Headers) != 1 || r.Headers[0] != e.Headers[0] || len(r.Asserts) != 1 || r.Asserts[0] != e.Asserts[0] {
		t.Fatalf("round trip: %+v from %q", r, src)
	}
	if !strings.Contains(src, "type: http") || !strings.Contains(src, "auth: none") {
		t.Fatalf("meta or auth missing: %q", src)
	}
	plain, err := New("Ping", 1, Edit{Method: "get", URL: "{{baseUrl}}/ping", BodyMode: "none"})
	if err != nil || strings.Contains(plain, "\nbody:") || strings.Contains(plain, "headers") {
		t.Fatalf("a plain GET: %q, %v", plain, err)
	}
	for _, bad := range []struct {
		name string
		seq  int
		e    Edit
	}{
		{"", 1, e}, {"two\nlines", 1, e}, {"x", 0, e}, {"x", 1, Edit{Method: "fetch", URL: "u", BodyMode: "none"}}, {"x", 1, Edit{Method: "get", BodyMode: "none"}},
	} {
		if _, err := New(bad.name, bad.seq, bad.e); !errors.Is(err, ErrInvalid) {
			t.Errorf("New(%q, %d, %+v) = %v, want ErrInvalid", bad.name, bad.seq, bad.e, err)
		}
	}
}
