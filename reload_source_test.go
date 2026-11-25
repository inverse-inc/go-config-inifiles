package inifiles

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestReloadFromBytesReparsesSource(t *testing.T) {
	src := []byte("[a]\nx=1\n")
	c, err := NewFromBytes(src)
	if err != nil {
		t.Fatal(err)
	}
	src[1] = 'z' // caller mutation must not affect the retained copy
	if err := c.NewVal("a", "x", "changed"); err != nil {
		t.Fatal(err)
	}
	if err := c.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if got := c.Sections(); !reflect.DeepEqual(got, []string{"a"}) {
		t.Fatalf("Sections = %v, want [a]", got)
	}
	if v, _ := c.Val("a", "x"); v != "1" {
		t.Fatalf("Val = %q, want 1 (in-memory change discarded)", v)
	}
}

func TestReloadFromReaderReparsesSource(t *testing.T) {
	c, err := NewFromReader(strings.NewReader("[a]\nx=1\n"))
	if err != nil {
		t.Fatal(err)
	}
	if err := c.DeleteSection("a"); err != nil {
		t.Fatal(err)
	}
	if err := c.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}
	if v, ok := c.Val("a", "x"); !ok || v != "1" {
		t.Fatalf("Val = %q,%v want 1,true", v, ok)
	}
}

func TestReloadPrefersFileNameOverSource(t *testing.T) {
	c, err := NewFromBytes([]byte("[a]\nx=1\n"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "f.ini")
	if err := os.WriteFile(path, []byte("[b]\ny=2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := c.SetFileName(path); err != nil {
		t.Fatal(err)
	}
	if err := c.Reload(); err != nil {
		t.Fatal(err)
	}
	if got := c.Sections(); !reflect.DeepEqual(got, []string{"b"}) {
		t.Fatalf("Sections = %v, want [b]", got)
	}
}

func TestSectionMapAndToMap(t *testing.T) {
	c, err := NewFromBytes([]byte("[d]\ndef=1\n[a]\nx=1\nm=<<EOT\nl1\nl2\nEOT\n"), WithDefault("d"))
	if err != nil {
		t.Fatal(err)
	}
	m, ok := c.SectionMap("a")
	if !ok {
		t.Fatal("SectionMap(a) not found")
	}
	want := map[string][]string{"x": {"1"}, "m": {"l1", "l2"}}
	if !reflect.DeepEqual(m, want) {
		t.Fatalf("SectionMap = %v, want %v (default-section params excluded)", m, want)
	}
	m["x"][0] = "mutated"
	if v, _ := c.Val("a", "x"); v != "1" {
		t.Fatalf("SectionMap result aliases config: Val = %q", v)
	}
	if _, ok := c.SectionMap("missing"); ok {
		t.Fatal("SectionMap(missing) reported found")
	}
	all := c.ToMap()
	if len(all) != 2 || !reflect.DeepEqual(all["d"], map[string][]string{"def": {"1"}}) {
		t.Fatalf("ToMap = %v", all)
	}
}

func TestSectionMapNoCase(t *testing.T) {
	c, err := NewFromBytes([]byte("[Sect]\nKey=V\n"), WithNoCase(true))
	if err != nil {
		t.Fatal(err)
	}
	m, ok := c.SectionMap("SECT")
	if !ok || !reflect.DeepEqual(m, map[string][]string{"key": {"V"}}) {
		t.Fatalf("SectionMap = %v,%v", m, ok)
	}
}
