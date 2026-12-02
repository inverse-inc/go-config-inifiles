package inifiles

import (
	"bytes"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

var errCustomINI = errors.New("invalid custom INI value")

type customINIValue struct {
	text string
}

var (
	_ Marshaler   = (*customINIValue)(nil)
	_ Unmarshaler = (*customINIValue)(nil)
)

func (v *customINIValue) MarshalINI() (string, error) {
	if v.text == "" {
		return "", errCustomINI
	}
	return "custom:" + v.text, nil
}

func (v *customINIValue) UnmarshalINI(raw string) error {
	text, ok := strings.CutPrefix(raw, "custom:")
	v.text = text
	if !ok {
		return errCustomINI
	}
	return nil
}

func TestStructCustomINIRoundTrip(t *testing.T) {
	type settings struct {
		Value customINIValue    `json:"value"`
		Items []*customINIValue `ini:"items" ini_sep:"|"`
	}
	want := settings{
		Value: customINIValue{text: "a"},
		Items: []*customINIValue{{text: "b"}, {text: "c"}},
	}
	cfg := New()
	if err := cfg.WriteStruct("settings", want); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if _, err := cfg.WriteTo(&output); err != nil {
		t.Fatal(err)
	}
	if got, want := output.String(), "[settings]\nvalue=custom:a\nitems=custom:b|custom:c\n"; got != want {
		t.Fatalf("output = %q, want %q", got, want)
	}
	cfg, err := NewFromBytes(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var got settings
	if err := cfg.ReadStruct("settings", &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ReadStruct = %+v, want %+v", got, want)
	}
}

func TestStructCustomINIErrors(t *testing.T) {
	type settings struct {
		Name  string
		Value *customINIValue
	}
	cfg, err := NewFromBytes([]byte("[settings]\nName=new\nValue=invalid\n"))
	if err != nil {
		t.Fatal(err)
	}
	original := &customINIValue{text: "keep"}
	got := settings{Name: "keep", Value: original}
	if err := cfg.ReadStruct("settings", &got); !errors.Is(err, errCustomINI) {
		t.Fatalf("ReadStruct error = %v, want custom error", err)
	}
	if got.Name != "keep" || got.Value != original || original.text != "keep" {
		t.Fatalf("failed read modified destination to %+v, value %+v", got, original)
	}
	if err := cfg.WriteStruct("settings", settings{Name: "changed", Value: &customINIValue{}}); !errors.Is(err, errCustomINI) {
		t.Fatalf("WriteStruct error = %v, want custom error", err)
	}
	if name, _ := cfg.Val("settings", "Name"); name != "new" {
		t.Fatalf("failed write modified the Name parameter to %q", name)
	}
	if err := cfg.WriteStruct("settings", settings{}); err == nil {
		t.Fatal("WriteStruct accepted a nil custom value")
	}
}

func TestStructFileRoundTrip(t *testing.T) {
	type port uint16
	type settings struct {
		Host    string `ini:"hostname"`
		Port    port   `ini:"port"`
		Debug   bool
		Offset  int8
		Ratio   float32
		Notes   string
		Session string `ini:"-"`
		private string
	}

	cfg, err := NewFromBytes([]byte("[server]\r\n# Host comment\r\nHOSTNAME=old\r\nextra=yes\r\n"), WithNoCase(true))
	if err != nil {
		t.Fatal(err)
	}
	want := settings{Host: "localhost", Port: 65535, Offset: -128, Ratio: 0.125, Notes: "first\nsecond"}
	if err := cfg.WriteStruct("Server", &want); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "config.ini")
	if err := cfg.WriteFile(path); err != nil {
		t.Fatal(err)
	}
	reloaded, err := NewFromFile(path, WithNoCase(true))
	if err != nil {
		t.Fatal(err)
	}
	got := settings{Debug: true, Session: "keep", private: "keep"}
	want.Session, want.private = "keep", "keep"
	if err := reloaded.ReadStruct("SERVER", &got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("ReadStruct = %+v, want %+v", got, want)
	}
	if extra, _ := reloaded.Val("server", "extra"); extra != "yes" {
		t.Fatalf("unmapped parameter = %q, want yes", extra)
	}
	if comments, _ := reloaded.GetParameterComment("server", "hostname"); len(comments) != 1 || comments[0] != "# Host comment" {
		t.Fatalf("parameter comments = %q", comments)
	}
	if reloaded.Exists("server", "Session") || reloaded.Exists("server", "private") {
		t.Fatal("skipped fields were written")
	}
}

func TestStructJSONTags(t *testing.T) {
	type settings struct {
		Port     uint16 `json:"port,omitempty"`
		Host     string `ini:"hostname" json:"host"`
		Debug    bool   `json:",omitempty"`
		INIOnly  string `ini:"ini_only" json:"-"`
		JSONOnly string `ini:"-" json:"json_only"`
		Skipped  string `json:"-"`
	}

	cfg := New()
	want := settings{Host: "localhost", INIOnly: "keep"}
	if err := cfg.WriteStruct("server", want); err != nil {
		t.Fatal(err)
	}
	wantKeys := "port,hostname,Debug,ini_only"
	if keys := strings.Join(cfg.Parameters("server"), ","); keys != wantKeys {
		t.Fatalf("parameters = %q, want %q", keys, wantKeys)
	}
	got := settings{Port: 80, Debug: true, JSONOnly: "preset", Skipped: "preset"}
	want.JSONOnly, want.Skipped = "preset", "preset"
	if err := cfg.ReadStruct("server", &got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("ReadStruct = %+v, want %+v", got, want)
	}
}

func TestStructLists(t *testing.T) {
	type port uint16
	type settings struct {
		Ports []port    `json:"ports"`
		Hosts [2]string `ini:"hosts" ini_sep:"|"`
		Flags []bool    `ini:"flags" ini_sep:","`
		Empty []string  `ini:"empty"`
	}
	cfg, err := NewFromBytes([]byte("[server]\nports=80 , \t443\nhosts=localhost | backup \nflags=true, false\nempty=\n"))
	if err != nil {
		t.Fatal(err)
	}
	want := settings{
		Ports: []port{80, 443},
		Hosts: [2]string{"localhost", "backup"},
		Flags: []bool{true, false},
		Empty: []string{},
	}
	var got settings
	if err := cfg.ReadStruct("server", &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ReadStruct = %+v, want %+v", got, want)
	}

	got.Hosts[0] = " localhost "
	if err := cfg.WriteStruct("server", got); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if _, err := cfg.WriteTo(&output); err != nil {
		t.Fatal(err)
	}
	if actual, expected := output.String(), "[server]\nports=80,443\nhosts=localhost|backup\nflags=true,false\nempty=\n"; actual != expected {
		t.Fatalf("output = %q, want %q", actual, expected)
	}
	reloaded, err := NewFromBytes(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	got = settings{}
	if err := reloaded.ReadStruct("server", &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("reloaded settings = %+v, want %+v", got, want)
	}
}

func TestStructIndexedListRoundTrip(t *testing.T) {
	type Auth struct {
		Actions []string `ini:"action" ini_indexed:"true"`
	}
	cfg, err := NewFromBytes([]byte("[section]\naction.1=value1\naction.0=value0\naction.note=keep\n"))
	if err != nil {
		t.Fatal(err)
	}
	var auth Auth
	if err := cfg.ReadStruct("section", &auth); err != nil {
		t.Fatal(err)
	}
	if want := []string{"value0", "value1"}; !reflect.DeepEqual(auth.Actions, want) {
		t.Fatalf("Actions = %q, want %q", auth.Actions, want)
	}

	auth.Actions = []string{"value,with,commas"}
	if err := cfg.WriteStruct("section", auth); err != nil {
		t.Fatal(err)
	}
	var output bytes.Buffer
	if _, err := cfg.WriteTo(&output); err != nil {
		t.Fatal(err)
	}
	if want := "[section]\naction.0=value,with,commas\naction.note=keep\n"; output.String() != want {
		t.Fatalf("output = %q, want %q", output.String(), want)
	}
	cfg, err = NewFromBytes(output.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	var got Auth
	if err := cfg.ReadStruct("section", &got); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, auth) {
		t.Fatalf("round-trip result = %+v, want %+v", got, auth)
	}
}

func TestStructIndexedListDefaultAndEmpty(t *testing.T) {
	type Auth struct {
		Actions []string `json:"action" ini_indexed:"true"`
	}
	cfg, err := NewFromBytes([]byte("[defaults]\nAction.0=default0\nAction.1=default1\n[section]\nAction.0=local\n"), WithDefault("defaults"), WithNoCase(true))
	if err != nil {
		t.Fatal(err)
	}
	var got Auth
	if err := cfg.ReadStruct("missing", &got); err != nil {
		t.Fatal(err)
	}
	if want := []string{"default0", "default1"}; !reflect.DeepEqual(got.Actions, want) {
		t.Fatalf("default Actions = %q, want %q", got.Actions, want)
	}
	if err := cfg.ReadStruct("section", &got); err != nil {
		t.Fatal(err)
	}
	if want := []string{"local"}; !reflect.DeepEqual(got.Actions, want) {
		t.Fatalf("local Actions = %q, want %q", got.Actions, want)
	}
	if err := cfg.WriteStruct("section", Auth{}); err != nil {
		t.Fatal(err)
	}
	if cfg.Exists("section", "action.0") || !cfg.Exists("section", "action") {
		t.Fatalf("expected only the empty list marker, got %q", cfg.Parameters("section"))
	}
	if err := cfg.ReadStruct("section", &got); err != nil {
		t.Fatal(err)
	}
	if got.Actions == nil || len(got.Actions) != 0 {
		t.Fatalf("cleared Actions = %#v, want an empty slice", got.Actions)
	}
}

func TestStructIndexedListWithoutDot(t *testing.T) {
	type Auth struct {
		Actions []string `ini:"action" ini_indexed:"no-dot"`
	}
	cfg, err := NewFromBytes([]byte("[section]\naction1=value1\naction.0=keep\naction0=value0\n"))
	if err != nil {
		t.Fatal(err)
	}
	var auth Auth
	if err := cfg.ReadStruct("section", &auth); err != nil {
		t.Fatal(err)
	}
	if want := []string{"value0", "value1"}; !reflect.DeepEqual(auth.Actions, want) {
		t.Fatalf("Actions = %q, want %q", auth.Actions, want)
	}

	for _, tc := range []struct {
		actions []string
		output  string
	}{
		{[]string{"updated"}, "[section]\naction.0=keep\naction0=updated\n"},
		{[]string{"first", "second"}, "[section]\naction.0=keep\naction0=first\naction1=second\n"},
	} {
		if err := cfg.WriteStruct("section", Auth{Actions: tc.actions}); err != nil {
			t.Fatal(err)
		}
		var output bytes.Buffer
		if _, err := cfg.WriteTo(&output); err != nil {
			t.Fatal(err)
		}
		if output.String() != tc.output {
			t.Fatalf("output = %q, want %q", output.String(), tc.output)
		}
	}
}

func TestStructIndexedListWithoutDotKeyConflicts(t *testing.T) {
	for _, src := range []any{
		struct {
			Actions []string `ini:"action" ini_indexed:"no-dot"`
			First   string   `ini:"action0"`
		}{},
		struct {
			Actions []string `ini:"action" ini_indexed:"true"`
			Other   []string `ini:"action." ini_indexed:"no-dot"`
		}{},
	} {
		cfg := New()
		if err := cfg.WriteStruct("section", src); err == nil || !strings.Contains(err.Error(), "both map to parameter") {
			t.Fatalf("WriteStruct error = %v, want conflicting key error for %T", err, src)
		}
	}
}

func TestStructIndexedListInvalidMapping(t *testing.T) {
	cfg, err := NewFromBytes([]byte("[section]\naction.1=value1\n"))
	if err != nil {
		t.Fatal(err)
	}
	got := struct {
		Actions []string `ini:"action" ini_indexed:"true"`
	}{Actions: []string{"preset"}}
	if err := cfg.ReadStruct("section", &got); err == nil || !strings.Contains(err.Error(), `missing indexed parameter "action.0"`) {
		t.Fatalf("ReadStruct error = %v, want missing index error", err)
	}
	if want := []string{"preset"}; !reflect.DeepEqual(got.Actions, want) {
		t.Fatalf("failed read modified Actions to %q", got.Actions)
	}

	bad := struct {
		First   string   `ini:"action.0"`
		Actions []string `ini:"action" ini_indexed:"true"`
	}{First: "first", Actions: []string{"second"}}
	if err := cfg.WriteStruct("section", bad); err == nil || !strings.Contains(err.Error(), `both map to parameter "action.0"`) {
		t.Fatalf("WriteStruct error = %v, want conflicting key error", err)
	}
	if cfg.Exists("section", "action.0") {
		t.Fatal("failed write added the conflicting key")
	}
}

func TestStructInvalidListItems(t *testing.T) {
	type settings struct {
		Hosts [2]string
		Ports []uint8
	}
	cfg := New()
	if err := cfg.NewVal("server", "Hosts", "a,b"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.NewVal("server", "Ports", "80,256"); err != nil {
		t.Fatal(err)
	}
	original := settings{Hosts: [2]string{"keep", "both"}, Ports: []uint8{21}}
	got := original
	if err := cfg.ReadStruct("server", &got); err == nil || !strings.Contains(err.Error(), "item 2") {
		t.Fatalf("ReadStruct error = %v, want second item error", err)
	}
	if !reflect.DeepEqual(got, settings{Hosts: original.Hosts, Ports: []uint8{21}}) {
		t.Fatalf("failed read modified destination to %+v", got)
	}
	if err := cfg.NewVal("server", "Hosts", "a"); err != nil {
		t.Fatal(err)
	}
	if err := cfg.ReadStruct("server", &got); err == nil || !strings.Contains(err.Error(), "expected array length 2, got 1") {
		t.Fatalf("ReadStruct error = %v, want wrong array length error", err)
	}

	bad := struct {
		Name  string
		Hosts []string
	}{Name: "new", Hosts: []string{"a,b"}}
	if err := cfg.WriteStruct("new", bad); err == nil || !strings.Contains(err.Error(), "contains the separator") {
		t.Fatalf("WriteStruct error = %v, want separator error", err)
	}
	if cfg.SectionExists("new") {
		t.Fatal("failed write created the section")
	}
}

func TestReadStructFallbackAndInvalidValue(t *testing.T) {
	type settings struct {
		Host  string
		Port  uint8
		Debug bool
	}
	cfg, err := NewFromBytes([]byte("[defaults]\nHost=localhost\n[server]\nPort=256\n"), WithDefault("defaults"))
	if err != nil {
		t.Fatal(err)
	}
	original := settings{Host: "initial", Port: 80, Debug: true}
	got := original
	if err := cfg.ReadStruct("server", &got); err == nil || !strings.Contains(err.Error(), `parameter "Port"`) {
		t.Fatalf("ReadStruct error = %v, want the out-of-range parameter", err)
	}
	if got != original {
		t.Fatalf("failed read modified destination to %+v", got)
	}
	if err := cfg.ReadStruct("missing", &got); err != nil {
		t.Fatal(err)
	}
	original.Host = "localhost"
	if got != original {
		t.Fatalf("ReadStruct = %+v, want %+v", got, original)
	}
}

func TestWriteStructValidatesBeforeUpdate(t *testing.T) {
	cfg := New(WithNoCase(true))
	tests := []struct {
		name string
		src  any
	}{
		{"nil pointer", (*struct{ Key string })(nil)},
		{"unsupported field", struct {
			Key   string
			Extra [][]string
		}{Key: "first"}},
		{"duplicate key", struct {
			Key   string
			Other string `ini:"KEY"`
		}{Key: "first"}},
		{"invalid key", struct {
			Key   string
			Other string `ini:"extra=bad"`
		}{Key: "first"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if err := cfg.WriteStruct("section", tt.src); err == nil {
				t.Fatal("WriteStruct succeeded with an invalid source")
			}
			if cfg.SectionExists("section") {
				t.Fatal("failed write created the section")
			}
		})
	}
}
