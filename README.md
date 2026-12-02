# inifiles

[![Go Reference](https://pkg.go.dev/badge/github.com/inverse-inc/go-config-inifiles.svg)](https://pkg.go.dev/github.com/inverse-inc/go-config-inifiles)

A Go port of the Perl [Config::IniFiles](https://metacpan.org/release/Config-IniFiles)
module for reading and writing `.ini`-style configuration files.

The port targets file-format and behavioral compatibility with
[Config::IniFiles 3.003000](https://metacpan.org/release/SHLOMIF/Config-IniFiles-3.003000)
through an idiomatic Go API.

## Features ported

- Sections (`[name]`), parameters (`key=value`), comments (`#`/`;`)
- Multi-line / here-doc values (`parm=<<EOT … EOT`), with collision-safe EOT
  marker selection
- Backslash line continuation (`-allowcontinue`)
- Trailing (end-of-line) comments (`-handle_trailing_comment`)
- Verbatim full-line comments, ordered sections and parameters, and a blank
  line between sections on output
- Line-ending detection and round-trip (`\n`, `\r`, `\r\n`, `\x15`)
- UTF-8 BOM stripping on the first line
- Case-insensitive mode (`-nocase`)
- `-default` section fallback and `-fallback` section for loose keys
- `-import` overlay/shadowing with delta output (`-delta`)
- Negative deltas (`; [sect] is deleted` / `; parm is deleted`)
- `-nomultiline` output, `-php_compat`, `-allowempty`
- Groups derived from section names (`Group Section Member`)
- Atomic file writes (temp file + rename) preserving source permissions
  unless overridden with `SetWriteMode`
- Refusal to write to a read-only destination

## Quick start

```go
import "github.com/inverse-inc/go-config-inifiles"

cfg, err := inifiles.NewFromFile("config.ini")
if err != nil { log.Fatal(err) }

v, ok := cfg.Val("Section", "Parameter")          // joined with "\n" if multi-line
lines, _ := cfg.Vals("Section", "Mult")            // []string

cfg.NewVal("Section", "New", "value")
if err := cfg.WriteFile("config.ini"); err != nil { log.Fatal(err) }
```

Constructors: `NewFromFile(path, opts...)`, `NewFromReader(r, opts...)`,
`NewFromBytes(b, opts...)`, `New(opts...)`.

### Read and write structs

Map a flat struct to a section using `ReadStruct` and `WriteStruct`.

```go
type ServerSettings struct {
    Host    string `ini:"hostname"`
    Port    uint16 `json:"port"`
    Debug   bool
    Session string `ini:"-"`
}

cfg, err := inifiles.NewFromFile("config.ini")
if err != nil { log.Fatal(err) }

settings := ServerSettings{Port: 8080}
if err := cfg.ReadStruct("server", &settings); err != nil { log.Fatal(err) }

settings.Debug = true
if err := cfg.WriteStruct("server", settings); err != nil { log.Fatal(err) }
if err := cfg.Rewrite(); err != nil { log.Fatal(err) }
```

Exported fields use the first available name from `ini:"name"`,
`json:"name"`, or the Go field name. Use `ini:"-"` to skip a field, or
`json:"-"` when there is no INI override. JSON options such as `omitempty`
are ignored, so `json:"port,omitempty"` uses the key `port` even when the
value is zero.

Supported field types are strings, booleans, signed and unsigned integers,
and floats, including named types with those underlying types. Arrays and
slices of these types use comma-separated values by default. Set `ini_sep`
to a single printable, non-whitespace character to use a different separator.

```go
type ServerLists struct {
    Ports []uint16  `json:"ports" ini_sep:","`
    Hosts [2]string `ini:"hosts" ini_sep:"|"`
}
```

`ports=80, 443` reads as two numbers, and `hosts=localhost | backup`
reads as two host names. Whitespace around items is trimmed on read and
write. A fixed-length array requires exactly its declared number of items.
An empty INI value represents an empty slice. Writing rejects a slice
containing a single empty string, or any item containing its separator or
an embedded line break. Values follow the usual INI syntax and config options.

`ReadStruct` uses the configured default section and keeps the current field
value when a key is missing. `WriteStruct` updates the in-memory config,
including fields with zero values. Use `WriteFile` or `Rewrite` to save it.

#### Numbered keys

Set `ini_indexed:"true"` on a slice or array to store one item per key.
Use `ini` or `json` to set the key prefix.

```go
type Auth struct {
    Actions []string `ini:"action" ini_indexed:"true"`
}
```

```ini
[section]
action.0=value0
action.1=value1
```

Use `ini_indexed:"no-dot"` for keys such as `action0` and `action1`.

```go
type Auth struct {
    Actions []string `ini:"action" ini_indexed:"no-dot"`
}
```

```ini
[section]
action0=value0
action1=value1
```

Indices start at zero and must be consecutive. `ReadStruct` orders items
by index regardless of their order in the file. A list in the requested
section takes precedence over a list in the default section. Writing a
shorter list removes its old higher-numbered keys. An empty list is written
as `action=`, which also overrides a default list.

#### Custom value formats

Implement `inifiles.Marshaler` and `inifiles.Unmarshaler` on a field type
to control its INI representation. For example, with `strconv` imported,
an `ID` field of type `HexID` stores decimal 255 as `ID=ff`.

```go
type HexID uint64

func (id HexID) MarshalINI() (string, error) {
    return strconv.FormatUint(uint64(id), 16), nil
}

func (id *HexID) UnmarshalINI(raw string) error {
    value, err := strconv.ParseUint(raw, 16, 64)
    if err != nil {
        return err
    }
    *id = HexID(value)
    return nil
}
```

The methods also work on list items. A named array or slice can implement
the methods for the entire field. Setting `ini_sep` or enabling `ini_indexed`
selects item-by-item encoding and decoding. During reads, `UnmarshalINI`
receives a fresh value for each key found. During writes, a nil pointer field
with a custom marshaler returns an error.

### Options (functional)

`WithDefault`, `WithFallback`, `WithNoCase`, `WithNoMultiline`,
`WithAllowContinue`, `WithAllowEmpty`, `WithNegativeDeltas`, `WithCommentChar`,
`WithAllowedCommentChars`, `WithTrailingComment`, `WithPHPCompat`,
`WithImport`, `WithReloadWarn`.

## API notes (Perl → Go)

This port replaces Perl-only constructs with idiomatic Go:

- The tied-hash interface (`$cfg{Section}{param}`) is exposed as explicit
  methods: `Sections`, `Parameters`, `Val`/`Vals`, `NewVal`/`SetVal`/
  `PushVal`/`DelVal`, `AddSection`/`DeleteSection`/`RenameSection`/
  `CopySection`, etc. An untied copy of a section (`%h = %{$ini{$s}}`) is
  `SectionMap(sect)`, and `ToMap()` copies the whole config; both return
  `map[string][]string` values and exclude default-section parameters.
- `wantarray` dual-context `val()` becomes `Val` (scalar, joined with `\n`)
  and `Vals` (slice).
- Errors use returned `error`s; accumulated parse errors are available via
  `Config.Errors() []ParseError`.
- Use `NewFromFile` for a path, `NewFromReader` for an `io.Reader` such as an
  `*os.File`, or `NewFromBytes` for in-memory input. `Reload` reopens a named
  file or re-parses the bytes captured by the reader or byte constructor.

## Compatibility differences

- **Taint mode** (Perl `-T`) has no Go equivalent; the taint-only assertions of
  tests 17 are dropped. (Their non-taint assertions are covered elsewhere.)
- **`OutputConfig()`** (writing to Perl's globally-selected filehandle) has no
  Go equivalent; use `WriteTo(io.Writer)`.
- **Comment characters** are supplied as literal runes with
  `WithCommentChar` and `WithAllowedCommentChars`. The Go parser requires
  printable punctuation or symbols and reserves `[`, `]`, `:`, and `=`.
- **Value and comment setters** follow the Go API's empty-argument rules.
  `NewVal` and `SetVal` with no values store an empty string. Setting a comment
  on a missing section or parameter can create that section or parameter.
- **Mixed line endings** are accepted on read and normalized to the detected
  first line ending on write. `WriteTo` writes that ending directly. On
  Windows, `WriteFile` uses CRLF for LF output.
- **Fallback sections** can acquire an explicit header on write if another
  section precedes them. This keeps their parameters in the right section on
  reload.
- **Section copies** include all copied values in delta output, including
  values inherited by the source section.
- **Array-context assignment** (`$ini{s} = @arr` assigning the element count)
  has no Go equivalent and is not reproduced.

## Testing

The Perl test suite (`config-inifiles/t/*.t`) has been translated to Go table
tests. Run:

```
go test ./...
go test -cover ./...
```

Test fixtures live under `testdata/` (copied verbatim from the Perl
distribution).

## License

MIT, derived from the Perl Config::IniFiles distribution. See [LICENSE](LICENSE).
