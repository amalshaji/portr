package models

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"testing"
)

func TestAllHasEveryTable(t *testing.T) {
	listed := make(map[string]bool)
	for _, model := range All() {
		listed[reflect.TypeOf(model).Elem().Name()] = true
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	table := regexp.MustCompile(`(?m)^func \((?:\w+ )?\*?(\w+)\) TableName\(\)`)
	found := 0
	for _, file := range files {
		source, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range table.FindAllStringSubmatch(string(source), -1) {
			found++
			if !listed[match[1]] {
				t.Errorf("%s is missing in All", match[1])
			}
		}
	}
	if found != len(listed) {
		t.Errorf("All has %d tables, the package has %d", len(listed), found)
	}
}
