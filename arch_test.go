package scyna

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

var importRe = regexp.MustCompile(`"(github\.com/scyna/impl/[^"]+)"`)

// TestDependencyDirection canh bất biến kiến trúc (kiểu fitness test ở doc 22):
// 3rd (x/*) phải thuần; engine/event chỉ giao tiếp qua interface, không phụ thuộc
// transport cụ thể. Bỏ qua file *_test.go vì test được phép wire implementation thật.
func TestDependencyDirection(t *testing.T) {
	type rule struct {
		dirPrefix string
		forbidden []string
		why       string
	}
	rules := []rule{
		{"x/", []string{"github.com/scyna/impl/engine", "github.com/scyna/impl/transport", "github.com/scyna/impl/event"}, "3rd (x/*) phải thuần, không phụ thuộc engine/transport/event"},
		{"engine/", []string{"github.com/scyna/impl/transport"}, "engine không được phụ thuộc transport cụ thể (chỉ qua interface)"},
		{"event/", []string{"github.com/scyna/impl/transport"}, "event chỉ dùng engine.Bus, không phụ thuộc transport cụ thể"},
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
