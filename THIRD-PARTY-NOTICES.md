# Third-party notices

What this repository and the binary contain from others. The license texts are in
`third_party/licenses/`; pass them on with the binary.

## The original

[@indaco/garmin-personal-mcp](https://github.com/indaco/garmin-personal-mcp) 0.20.0, MIT. The server is
a port of it, and the tool descriptions and prompts are its texts. Its copyright notice is in `LICENSE`.

## Garmin's FIT SDK

[@garmin/fitsdk](https://github.com/garmin/fit-javascript-sdk) 21.225.0, Flexible and Interoperable Data
Transfer (FIT) Protocol License (`garmin_fitsdk.LICENSE.txt`). Three files follow it and are under that
license, not under the MIT license or 0BSD:

- `fitprofile_gen.go`: names, scales and units of .FIT fields, generated from the SDK's profile.
- `fit.go`: a decoder written after the SDK's `src/decoder.js`.
- `testdata/exercises.json`: a made-up exercise catalogue for the tests, with the exercise names of the
  SDK's profile. `tools/parity/mkcat.mjs` writes it.

## Go modules, in `vendor/`

- github.com/modelcontextprotocol/go-sdk v1.9.1, Apache-2.0 and MIT: the MCP protocol. The only direct
  dependency; it needs all the others.
- github.com/google/jsonschema-go v0.4.3, MIT
- github.com/segmentio/asm v1.1.3, MIT
- github.com/segmentio/encoding v0.5.4, MIT
- github.com/yosida95/uritemplate/v3 v3.0.2, BSD-3-Clause
- golang.org/x/oauth2 v0.35.0, BSD-3-Clause
- golang.org/x/sync v0.20.0, BSD-3-Clause
- golang.org/x/sys v0.41.0, BSD-3-Clause
- golang.org/x/time v0.15.0, BSD-3-Clause

Go's standard library, which is most of the binary, is BSD-3-Clause.
