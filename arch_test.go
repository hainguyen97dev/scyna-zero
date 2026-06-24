package scyna

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var importRe = regexp.MustCompile(`"(github\.com/scyna/impl/[^"]+)"`)
// importLineRe matches a single import path line: optional whitespace, a quoted path with
// only path-safe characters (letters, digits, dots, slashes, hyphens, underscores).
var importLineRe = regexp.MustCompile(`^\s+"([a-zA-Z][a-zA-Z0-9.\-_/]+)"\s*$`)

func TestDependencyDirection(t *testing.T) {
	type rule struct {
		dirPrefix string
		forbidden []string
		why       string
	}
	rules := []rule{
		{
			"core/",
			[]string{
				"github.com/scyna/impl/lib",
				"github.com/scyna/impl/engine",
				"github.com/scyna/impl/event",
				"github.com/scyna/impl/transport",
			},
			"core là contract thuần, stdlib-only",
		},
		{
			"lib/",
			[]string{
				"github.com/scyna/impl/core",
				"github.com/scyna/impl/engine",
				"github.com/scyna/impl/event",
				"github.com/scyna/impl/transport",
			},
			"lib là stdlib-only utility, reusable ngoài scyna",
		},
		{
			"engine/",
			[]string{"github.com/scyna/impl/transport"},
			"engine không biết transport cụ thể, chỉ qua core interface",
		},
		{
			"event/",
			[]string{
				"github.com/scyna/impl/engine",
				"github.com/scyna/impl/transport",
			},
			"event chỉ dùng core.Bus + core.Event",
		},
		{
			"transport/",
			[]string{"github.com/scyna/impl/engine"},
			"transport chỉ implement core interface, không biết engine runtime",
		},
	}

	err := filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel := filepath.ToSlash(path)
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range importRe.FindAllStringSubmatch(string(data), -1) {
			imp := m[1]
			for _, r := range rules {
				if !strings.HasPrefix(rel, r.dirPrefix) {
					continue
				}
				for _, f := range r.forbidden {
					if imp == f || strings.HasPrefix(imp, f+"/") {
						t.Errorf("%s vi phạm ranh giới: import %s — %s", rel, imp, r.why)
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestStdlibOnly canh rằng core/ không có third-party import.
// lib/* cho phép intra-lib imports và controlled third-party (vd: golang.org/x);
// isolation của lib/ với engine/event/transport được canh bởi TestDependencyDirection.
// Heuristic: stdlib packages không có dấu "." trong path segment đầu tiên.
func TestStdlibOnly(t *testing.T) {
	dirs := []string{"core/"}
	err := filepath.Walk(".", func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		if info.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel := filepath.ToSlash(path)
		inScope := false
		for _, d := range dirs {
			if strings.HasPrefix(rel, d) {
				inScope = true
				break
			}
		}
		if !inScope {
			return nil
		}
		data, _ := os.ReadFile(path)
		for _, line := range strings.Split(string(data), "\n") {
			m := importLineRe.FindStringSubmatch(line)
			if m == nil {
				continue
			}
			imp := m[1]
			first := strings.SplitN(imp, "/", 2)[0]
			if strings.Contains(first, ".") {
				t.Errorf("%s: non-stdlib import %q (core/ và lib/* phải stdlib-only)", rel, imp)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
