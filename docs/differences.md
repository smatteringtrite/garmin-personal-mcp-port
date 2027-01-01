# Differences from the original

Compared with [indaco/garmin-personal-mcp](https://github.com/indaco/garmin-personal-mcp) 0.20.0.
What is not listed here is meant to be the same, down to the byte. If it is not, that is a bug.

## Behavior

- *User-Agent:* `garmin-personal-mcp-port/0.20.0 (Go)`. The original sends `node`.
- *Network errors* start with the same words, but the reason is Go's, and the host is added at the
  end: `... (host personal.connectapi.garmin.com)`.
- *A key that Garmin refused* (HTTP 401 or 403) is not sent again for 60 seconds. Calls in between get
  the same error without a request. The original sends it with every call.
- *The key can come through a pipe.* With `GARMIN_API_KEY_FILE=/dev/fd/3` the server reads descriptor 3
  once, at the start, and closes it. The launcher uses this.
- *Exercise names* come from FIT SDK 21.225.0, which has about 100 more than the original's 21.223.0.
  For those, the original gives the category only.
- *Redirects:* the request with the key follows none. Others follow at most 10, and never from https
  to http.
- *Lists of tools* are in alphabetical order, and read-only tools also say `idempotentHint: false`,
  which is the default.
- *Unknown tools and wrong prompt arguments* get the messages of the Go SDK.
- *Commands:* only `--version`.

The log (`~/.cache/garmin-personal-mcp/garmin-personal-mcp.log`), the data folder and all environment
variables are the original's, so both programs can run side by side and share files.

## Limits

The original reads whatever it is sent. The port refuses what is far outside real data, with an error
for that one call.

- *Token answer:* 1 MB, and a token is kept for 24 hours at most.
- *JSON answer:* 64 MB.
- *Activity file, zipped or not:* 128 MB.
- *Exercise catalogue:* 32 MB.
- *One .FIT file:* 20,000 laps, 20,000 sets, 2,000 workout steps, 2,000 exercise titles, 1,000 sessions,
  100 workouts.
- *One line from the MCP client:* 16 MB. A longer or malformed line ends the server with an error.

Control characters are removed from what goes to the log, long lines are cut, and the log is never
opened through a symbolic link. An exercise catalogue on disk that cannot be read is downloaded again.

## The launcher

`garmin-mcp-port-keychain.sh` is not part of the original. It does not start the server if

- the SHA-256 or the SHA3-256 of the binary is not the pinned one,
- another user could change the binary or its folder, or
- `PINNED_TEAM_ID` is set and macOS does not confirm a Developer ID signature of that team.

The server gets a fresh environment: only the settings that `--help` lists, and `TZ`.
