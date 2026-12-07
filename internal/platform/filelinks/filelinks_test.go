// SPDX-License-Identifier: AGPL-3.0-only
// Copyright (C) 2026 Ujj Norbert

package filelinks

import (
	"reflect"
	"strings"
	"testing"
	"unicode"
)

func TestFileLinks(t *testing.T) {
	tests := []struct {
		name string
		text string
		want []string
	}{
		{
			name: "empty",
			text: "",
			want: nil,
		},
		{
			name: "hungarian text with trailing comma and dot",
			text: "A logfájl elkészült: /home/alice/logs/scheduler.log, nézd meg! További részletek: /var/log/app.log.",
			want: []string{"/home/alice/logs/scheduler.log", "/var/log/app.log"},
		},
		{
			name: "markdown file URL and bare path",
			text: "Lásd az eredményt [itt](file:///home/alice/report.md) vagy [itt](/mnt/data/stats.csv).",
			want: []string{"/home/alice/report.md", "/mnt/data/stats.csv"},
		},
		{
			name: "code spans with backticks",
			text: "A kimenet a `/tmp/script.sh` és `/opt/myapp/output.json` fájlokban van.",
			want: []string{"/tmp/script.sh", "/opt/myapp/output.json"},
		},
		{
			name: "links at the very end of text",
			text: "A végleges riport itt érhető el: /srv/reports/final.pdf",
			want: []string{"/srv/reports/final.pdf"},
		},
		{
			name: "two links on one line",
			text: "Összehasonlítás: /home/user/a.txt és /home/user/b.txt között.",
			want: []string{"/home/user/a.txt", "/home/user/b.txt"},
		},
		{
			name: "web URLs must not match",
			text: "Lásd: https://github.com/home/user/repo és http://example.com/mnt/data vagy https://host.domain:8080/tmp/x.",
			want: nil,
		},
		{
			name: "URL escapes in file URLs",
			text: "Elérési út: file:///home/alice/my%20documents/project%20report.md",
			want: []string{"/home/alice/my documents/project report.md"},
		},
		{
			name: "duplicates and order preservation",
			text: "Először /home/user/a.txt, aztán /mnt/b.txt, majd újra file:///home/user/a.txt és /mnt/b.txt.",
			want: []string{"/home/user/a.txt", "/mnt/b.txt"},
		},
		{
			name: "home tilde prefix",
			text: "A profil konfigurációja: ~/app_config.json található.",
			want: []string{"~/app_config.json"},
		},
		{
			name: "quotes double and single and brackets",
			text: "Fájlok: \"/root/setup.log\", '/tmp/cache.db', és </var/data.bin>.",
			want: []string{"/root/setup.log", "/tmp/cache.db", "/var/data.bin"},
		},
		{
			name: "bare prefix without file path is ignored",
			text: "Csak a mappa neve: /home/ és ~/ önmagában.",
			want: nil,
		},
		{
			name: "file links with line and range suffixes",
			text: "Nézd meg: /home/alice/logs/scheduler.log:42-58, /var/log/app.log:12 és file:///tmp/test.go:10-20.",
			want: []string{"/home/alice/logs/scheduler.log", "/var/log/app.log", "/tmp/test.go"},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := FileLinks(tc.text)
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("FileLinks(%q) = %v; want %v", tc.text, got, tc.want)
			}
		})
	}
}

func FuzzFileLinks(f *testing.F) {
	for _, s := range []string{
		"see /home/alice/p/a.go:12 and file:///home/alice/p/b%20c.txt",
		"`/etc/passwd` (/home/alice/x) [link](/home/alice/y)",
		"", "/", "file://", "/home/\x00/a",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, text string) {
		seen := map[string]bool{}
		for _, l := range FileLinks(text) {
			if l == "" || l == "/" {
				t.Fatalf("empty link from %q", text)
			}
			if seen[l] {
				t.Fatalf("duplicate link %q from %q", l, text)
			}
			seen[l] = true
			// A file:// URL is decoded ("b%20c.txt" is "b c.txt"), so a
			// space is fine; a control character (a decoded %00 or %0A)
			// is not a path the guard should fetch or the chat should show.
			for _, r := range l {
				if unicode.IsControl(r) {
					t.Fatalf("link %q from %q holds a control character", l, text)
				}
			}
		}
		if got := trimLineSuffix(text); !strings.HasPrefix(text, got) {
			t.Fatalf("trimLineSuffix(%q) = %q is not a prefix", text, got)
		}
		_ = decodeFileURL(text)
	})
}

func TestNormalizePath(t *testing.T) {
	for in, want := range map[string]string{
		"  /home/a/b.go. ":             "/home/a/b.go",
		"file:///home/a/b%20c.txt,":    "/home/a/b c.txt",
		"file://localhost/home/a/x.md": "/home/a/x.md",
	} {
		if got := NormalizePath(in); got != want {
			t.Errorf("NormalizePath(%q) = %q, want %q", in, got, want)
		}
	}
}
