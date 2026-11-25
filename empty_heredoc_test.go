package inifiles

import (
	"bytes"
	"errors"
	"reflect"
	"testing"
)

// An empty here-doc (`p=<<EOT` immediately followed by `EOT`) makes Perl call
// newval with no values, storing undef. Expected results below were captured
// from Config::IniFiles.
const emptyHereDocINI = `[default]
a=fromdefault

[s]
# comment for a
a=<<EOT
EOT
b=<<EOT
EOT
b=second
c=1
c=<<EOT
EOT
`

func TestEmptyHereDocMatchesPerl(t *testing.T) {
	cfg, err := NewFromBytes([]byte(emptyHereDocINI), WithDefault("default"))
	if err != nil {
		t.Fatalf("NewFromBytes: %v", err)
	}

	// a: undef in [s] -> falls back to the default section.
	if v, ok := cfg.Val("s", "a"); !ok || v != "fromdefault" {
		t.Errorf("Val(s,a) = %q,%v; want fromdefault,true", v, ok)
	}
	// b: undef, no default -> not found; the later b=second is dropped.
	if v, ok := cfg.Val("s", "b"); ok {
		t.Errorf("Val(s,b) = %q,true; want not found", v)
	}
	if got := cfg.ValWithDefault("s", "b", "DEF"); got != "DEF" {
		t.Errorf("ValWithDefault(s,b) = %q; want DEF", got)
	}
	if v, ok := cfg.Vals("s", "b"); ok || v != nil {
		t.Errorf("Vals(s,b) = %q,%v; want nil,false", v, ok)
	}
	// c: an empty here-doc after an existing value is a no-op push.
	if v, ok := cfg.Vals("s", "c"); !ok || !reflect.DeepEqual(v, []string{"1"}) {
		t.Errorf("Vals(s,c) = %q,%v; want [1],true", v, ok)
	}

	for _, p := range []string{"a", "b", "c"} {
		if !cfg.Exists("s", p) {
			t.Errorf("Exists(s,%s) = false; want true", p)
		}
	}
	if got, want := cfg.Parameters("s"), []string{"a", "b", "c"}; !reflect.DeepEqual(got, want) {
		t.Errorf("Parameters(s) = %q; want %q", got, want)
	}

	// SetVal/PushVal refuse an undef value, like Perl's defined() check.
	if err := cfg.SetVal("s", "b", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("SetVal on undef = %v; want ErrNotFound", err)
	}
	if err := cfg.PushVal("s", "b", "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("PushVal on undef = %v; want ErrNotFound", err)
	}

	// Undef params are omitted from output, comments included.
	var buf bytes.Buffer
	if _, err := cfg.WriteTo(&buf); err != nil {
		t.Fatalf("WriteTo: %v", err)
	}
	if got, want := buf.String(), "[default]\na=fromdefault\n\n[s]\nc=1\n"; got != want {
		t.Errorf("output:\n%s\nwant:\n%s", got, want)
	}

	// In a delta, Perl reports undef params as deleted.
	buf.Reset()
	if _, err := cfg.WriteToDelta(&buf); err != nil {
		t.Fatalf("WriteToDelta: %v", err)
	}
	if got, want := buf.String(), "[default]\na=fromdefault\n\n[s]\n# a is deleted\n# b is deleted\nc=1\n"; got != want {
		t.Errorf("delta output:\n%s\nwant:\n%s", got, want)
	}
}
