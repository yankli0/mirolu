# Declarative TOML Config and Two-Stage Decoding

Mirolu v1 authors **Inventory** nodes and **Modules** as declarative TOML files (with JSON also supported) using a two-stage decoding pipeline: `core.FormatDecoder` (`Parse(data []byte) (map[string]any, error)`) is the multi-adapter seam that parses raw files by extension (`.toml` via `github.com/pelletier/go-toml/v2`, `.json` via `encoding/json/v2`), and a plain `DecodeMap(raw map[string]any, dst any) error` function (backed by `encoding/json/v2` with `RejectUnknownMembers(true)`) binds the resulting maps into typed **Resource**, **Transport**, and spec structs. Local **Module** files are rendered with Go's stdlib `text/template` (`missingkey=error`) over `{ Name, Facts, Inputs }` *before* format parsing.

## Considered Options

- **Format-specific struct tags (`toml:"..."` alongside `json:"..."`)**: rejected because every **Resource** and **Transport** struct would need duplicate tags for each supported format and v2 format plugins would require invasive struct changes.
- **Separate `core.Decoder` interface for map-to-struct binding**: rejected as a hypothetical 1-adapter seam because map-to-struct binding is always `encoding/json/v2` against `json:"..."` tags; all format variation lives behind `core.FormatDecoder`.
- **JSON-only configuration**: rejected because JSON lacks comments and multiline strings, making hand-authored personal fleet configs ergonomic to maintain.
- **String-value-only templating after parsing**: rejected because it prevents conditional resource blocks (`{{ if ... }}`) and loops (`{{ range ... }}`) needed to share one **Module** across desktops, laptops, and servers.
- **Go-compiled modules in the personal config repo**: rejected because changing host config should not require a Go toolchain or binary rebuild.

## Consequences

- Every **Resource** and **Transport** config struct needs only a single set of `json:"..."` tags while getting strict unknown-field rejection for both TOML and JSON inputs.
- Custom fields (such as `FileMode`) implement `UnmarshalJSON` once on a typed value rather than per-resource wrapper structs in `internal/registry`.
- Adding a new config file format in v2 only requires registering a `core.FormatDecoder` on `Registry` by extension.
- Pre-parse `text/template` rendering means template syntax errors or missing keys fail fast during inventory load before any **Transport** or **Node** is touched.
