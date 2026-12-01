package inifiles

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
)

func TestPerlCompat_ReplaceValuePreservesOrderAndMetadata(t *testing.T) {
	base, err := NewFromBytes([]byte("[s]\n# keep\np=<<END\na\nb\nEND\nq=last\n"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := NewFromBytes([]byte("[s]\np=local\n"), WithImport(base))
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.NewVal("s", "p", "first", "second"); err != nil {
		t.Fatal(err)
	}
	if got := cfg.Parameters("s"); !reflect.DeepEqual(got, []string{"p", "q"}) {
		t.Errorf("Parameters(s) = %v, want [p q]", got)
	}
	var delta bytes.Buffer
	if _, err := cfg.WriteToDelta(&delta); err != nil {
		t.Fatal(err)
	}
	want := "[s]\n# keep\np= <<END\nfirst\nsecond\nEND\n"
	if got := delta.String(); got != want {
		t.Errorf("delta = %q, want %q", got, want)
	}
}

func TestPerlCompat_DeltaIncludesCopiedValuesAndComments(t *testing.T) {
	base, err := NewFromBytes([]byte("[root]\np=v\n[root child]\np=child\n[other]\np=v\n"), WithNoCase(true))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := NewFromBytes([]byte("# local section comment\n[root]\n# standalone comment\n[other]\n"),
		WithImport(base), WithNoCase(true))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cfg.SetParameterComment("root", "p", "local parameter comment"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.CopySection("ROOT", "COPY", true); err != nil {
		t.Fatal(err)
	}
	var delta bytes.Buffer
	if _, err := cfg.WriteToDelta(&delta); err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewFromBytes(delta.Bytes(), WithImport(base), WithNoCase(true))
	if err != nil {
		t.Fatal(err)
	}
	for _, section := range []string{"root", "copy"} {
		if got, _ := reloaded.GetSectionComment(section); !reflect.DeepEqual(got, []string{"# local section comment"}) {
			t.Errorf("section %q comments = %v", section, got)
		}
		if got, _ := reloaded.GetParameterComment(section, "p"); !reflect.DeepEqual(got, []string{"# local parameter comment"}) {
			t.Errorf("section %q parameter comments = %v", section, got)
		}
	}
	if got, ok := reloaded.Val("copy child", "p"); !ok || got != "child" {
		t.Errorf("Val(copy child, p) = (%q, %v), want (child, true)", got, ok)
	}
	if got, _ := reloaded.GetSectionComment("other"); !reflect.DeepEqual(got, []string{"# standalone comment"}) {
		t.Errorf("section other comments = %v, want [# standalone comment]", got)
	}
}

func TestPerlCompat_AllowedUnicodeCommentLeader(t *testing.T) {
	cfg, err := NewFromBytes([]byte(" § heading\n[s]\np=v § trailing\n"),
		WithCommentChar('§'), WithTrailingComment(true))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := cfg.Val("s", "p"); !ok || got != "v" {
		t.Errorf("Val(s, p) = (%q, %v), want (v, true)", got, ok)
	}
	if got, _ := cfg.GetParameterTrailingComment("s", "p"); got != "trailing" {
		t.Errorf("trailing comment = %q, want trailing", got)
	}
	var out bytes.Buffer
	if _, err := cfg.WriteTo(&out); err != nil {
		t.Fatal(err)
	}
	if got := out.String(); got != " § heading\n[s]\np=v § trailing\n" {
		t.Errorf("output = %q", got)
	}
}

func TestPerlCompat_FallbackRoundTripAfterImport(t *testing.T) {
	base, err := NewFromBytes([]byte("[base]\nk=original\n"))
	if err != nil {
		t.Fatal(err)
	}
	cfg, err := NewFromBytes([]byte("k=loose\n"), WithImport(base), WithFallback("loose"))
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if _, err := cfg.WriteTo(&out); err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewFromReader(strings.NewReader(out.String()), WithFallback("loose"))
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := reloaded.Val("loose", "k"); !ok || got != "loose" {
		t.Errorf("Val(loose, k) = (%q, %v), want (loose, true)", got, ok)
	}
	if got, ok := reloaded.Val("base", "k"); !ok || got != "original" {
		t.Errorf("Val(base, k) = (%q, %v), want (original, true)", got, ok)
	}
}

func TestPerlCompat_AssignmentAfterCurrentSectionDeletion(t *testing.T) {
	input := "[s]\nold=gone\n# [s] is deleted\nnew=kept\n"
	cfg, err := NewFromBytes([]byte(input), WithNegativeDeltas(true))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Parameters("s"); !reflect.DeepEqual(got, []string{"new"}) {
		t.Errorf("Parameters(s) = %v, want [new]", got)
	}
}
