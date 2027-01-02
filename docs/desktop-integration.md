# Desktop CLI compatibility

The `zn` Go CLI and TUI expose desktop integration protocol 1 through
`zn --desktop-integration`. Desktop bundles a pinned release archive, verifies it,
and installs a persistent copy. No Node installation is needed for that copy.

## Desktop-managed updates

The bundled pin is where a desktop install starts, not where it stays. ZenNotes
desktop checks once a day (and on demand from Settings > CLI > Check for updates)
for two assets of the latest ZenNotes/tui release:

```text
https://github.com/ZenNotes/tui/releases/latest/download/terminal-release.json
https://github.com/ZenNotes/tui/releases/latest/download/terminal-release.json.sig
```

`terminal-release.json` has the same schema as the desktop's bundled pin
(`apps/desktop/terminal-release.json` in the desktop repository): the repository,
the integration protocol, the version, the source commit, and a URL and SHA-256
for each platform, keyed by the desktop's `${process.platform}-${process.arch}`:

| Key | Archive |
| --- | --- |
| `darwin-arm64` | `zn_<version>_darwin_arm64.tar.gz` |
| `darwin-x64` | `zn_<version>_darwin_amd64.tar.gz` |
| `linux-arm64` | `zn_<version>_linux_arm64.tar.gz` |
| `linux-x64` | `zn_<version>_linux_amd64.tar.gz` |
| `win32-arm64` | `zn_<version>_windows_arm64.zip` |
| `win32-x64` | `zn_<version>_windows_amd64.zip` |

Each URL is `https://github.com/ZenNotes/tui/releases/download/v<version>/<archive>`,
the versioned GoReleaser archive, never the unversioned copy. A tar.gz holds the
executable as its top-level `zn` entry, a zip as its top-level `zn.exe` entry.
The `win32-*` keys arrived later than the others. Desktop reads only the key for
the machine it runs on, so builds from before them accept the manifest unchanged
and never look at the Windows entries.

It is 2-space indented JSON ending in one newline, with the artifact keys in
sorted order, byte for byte what `JSON.stringify(value, null, 2) + "\n"` writes,
so a desktop release can adopt a verified manifest as its new pin unchanged.

The release workflow writes both files with `scripts/releasemanifest` after
GoReleaser. It checks every archive against `checksums.txt` and takes `protocol`
from the released Linux x64 binary's own `zn --desktop-integration` output, which
must also report the tagged version. The signature file is:

```json
{
  "keyId": "zn-release-1",
  "algorithm": "ed25519",
  "signature": "<base64 of the 64-byte Ed25519 signature>"
}
```

The signature covers the exact bytes of `terminal-release.json`. Desktop ships
the public key for every key id it trusts; this repository keeps the matching copy
at `packaging/release-signing/zn-release-1.pub` (base64 of the raw 32-byte key),
which the workflow verifies against before uploading. A manifest with a missing,
unknown or invalid signature is ignored, and so is a release without these assets.

Desktop installs a release only when its version is newer than the managed CLI
and its `protocol` is one that desktop build supports, after the platform archive
matches the manifest's SHA-256. The new version is installed next to the current
one, and the previous version is kept so desktop can roll back to it. Desktop
never downgrades and never touches a Homebrew, Go or manually installed `zn`.
For a desktop-managed executable, `zn update` refuses to replace it and points to
Settings > CLI > Check for updates; `zn update --check` still reports the latest
release.

A protocol change still needs a desktop release. Desktop builds that do not
support the new protocol keep their current CLI, so ship the desktop update that
speaks it before relying on the new CLI. Rotating the signing key works the same
way: the new public key must reach users in a desktop release before any CLI
release is signed with it.

## Windows: the zn.desktop.json sidecar

On macOS and Linux desktop runs its `zn` through a shell launcher that exports
`ZENNOTES_WORKSPACE_SOURCE=app` and `ZENNOTES_APP_PATH`. Windows has no launcher:
desktop copies the release's `zn.exe` into a folder it owns, under its user data
(`...\ZenNotes\cli\bin\zn.exe`), puts that folder on the user's PATH, and writes
`zn.desktop.json` beside the executable:

```json
{"schemaVersion":1,"appPath":"C:\\Users\\alice\\AppData\\Local\\Programs\\ZenNotes\\ZenNotes.exe"}
```

When `zn` starts, it resolves `os.Executable()` through any symlinks and looks for
`zn.desktop.json` in that directory, and nowhere else. If it is there and valid:

- `ZENNOTES_WORKSPACE_SOURCE` defaults to `app` and, when the file has an
  `appPath`, `ZENNOTES_APP_PATH` to it, each only when it is unset or empty, as
  the launcher's `${VAR:=value}` does. A value the user set wins.
- `zn update` treats the installation as desktop-managed: it refuses and points
  to Settings > CLI > Check for updates, as it does for the copies under
  `cli/terminal/versions/` (matched with either slash). `zn update --check` still
  reports the latest release.

The file is valid when it is a regular file (not a symlink, directory or device)
of at most 16 KiB, holding a JSON object whose `schemaVersion` is the integer `1`.
Keys match exactly, as `JSON.parse` reads them: `SchemaVersion` or `APPPATH` is
just an unknown field. `appPath` is optional: development builds of desktop
write `{"schemaVersion":1}` alone, which still marks the copy as the app's, and
`zn open` then finds the app the usual way. When present, `appPath` must be a
non-empty absolute path for the platform with no NUL or line break (`null`
counts as absent). A UTF-8 byte order mark and fields `zn` does not know are
allowed.

The file must also come from someone who could already replace `zn` itself,
since its `appPath` is what `zn open` runs. On Windows its owner is the user
running `zn`, the owner of `zn.exe`, the Administrators group (the owner of what
an elevated process creates) or SYSTEM; a file system that records no owner,
such as FAT, passes. On macOS and Linux its owner is the user running `zn`, the
executable's owner or root, and it is not writable by group or others. Desktop
writes both files itself, so its copy always qualifies; a file another user
planted beside a `zn` they cannot replace (in `/tmp`, or under `C:\ProgramData`,
where every user may add files) does not.

Anything else is ignored without a message, so a damaged or untrusted file makes
`zn` behave as a standalone install rather than fail. A future change that older
`zn` must not misread needs a new `schemaVersion`; adding fields does not.

The check is the same on every platform, so it does nothing on macOS or Linux
unless a file of that name sits beside the executable.

## Workspace selection

Desktop-managed commands set `ZENNOTES_WORKSPACE_SOURCE=app` (through the launcher
on macOS and Linux, the sidecar on Windows). They use desktop
vault/profile names, credentials and current selection. A terminal workspace with
the same name cannot redirect an existing desktop script or MCP client.

The desktop keeps server tokens in the OS secret store, which zn cannot read. When
neither `--token`, `ZENNOTES_REMOTE_TOKEN` nor the desktop profile supplies one, app
mode uses the token `zn connect` saved for the same server URL. The lookup is keyed
by the URL the desktop selected, so it authenticates that server and never selects
a different one. For an `https://` URL it also finds a token saved under the same
address with `http://`, for a server that moved up to https; never the other way
around. Both apps read an address by the same rule
(`packages/shared-domain/src/server-address.ts` there, `internal/remote/address.go`
here), because the address is the key. Since desktop 2.69 the app can write that entry itself, on request:
Settings > Connectors > Server token > Let assistants use it (the page is named
MCP before desktop 2.96). It writes the same
`credentials.toml` line `zn connect --no-default` would, removes it again on Stop
sharing or when the server is forgotten, and never touches a token saved with
`zn connect`.

`zn tui` defaults to the separately saved terminal workspace. Explicit selectors
and `--workspace-source app|terminal` take precedence. MCP resolves the workspace
again before every tool call and follows a desktop switch once `vault_info`
confirms it. Until then every other tool stops with a message naming the old and
new workspace, so a switch never redirects in-flight edits.

`zn mcp --allow-path`, `--deny-path`, `--read-only` and `--access` (ZenNotes/tui#21)
apply to whichever workspace the server follows. Entries are vault-relative, so a
switch applies the same paths to the new vault; a `--deny-path` the new vault does
not have shares nothing there. The desktop's bundled MCP server (`out/main/mcp.js`
and the desktop's own `zn mcp`) takes the same flags with the same rules, from
`packages/shared-domain/src/mcp-scope.ts` in ZenNotes/zennotes, and both engines
answer the shared fixture `internal/mcp/testdata/mcp-scope.json` the same way on
the tools they share (`zn mcp` has eleven the desktop's does not yet), so a
client is scoped whichever runtime Settings → Connectors installed for it (the page
is named MCP before desktop 2.96). Settings → Connectors shows a client with
hand-added flags as needing an update; updating it there drops them.

## Creation dates

Linux reads filesystem birth time using `statx` where supported; ctime is only a
fallback. Before replacing an existing note atomically, the CLI stores its original
creation date in `.zennotes/note-metadata/<note-path>.metadata.json`:

```json
{"version":1,"createdAt":1600000000123}
```

`createdAt` is a positive integer Unix timestamp in milliseconds, at most
8640000000000000. Updated desktop builds and the CLI prefer this value over native
filesystem time. The file contains no note text, and Markdown bytes remain exact.

The sidecar is committed before note replacement. An unreadable, corrupt or
unsupported sidecar stops the save before changing the note. Read-only views fall
back to filesystem dates so damaged metadata cannot hide Markdown. Renaming or
moving a note or folder also moves its metadata; an occupied destination blocks
the move. Permanent deletion removes it. New notes and duplicates get new dates.

Keep the `.zennotes` directory with the vault when copying or backing it up.
Creation metadata is supported by Go 0.2.0 and the corresponding desktop update.
Older clients still use filesystem dates and do not maintain these sidecars when
moving or deleting files. Moves outside supported ZenNotes clients must also move
the matching metadata if the logical date should be retained. Cloud support needs
the matching client and server path-allowlist update before the desktop release.

This does not make simultaneous content edits mergeable. Atomic replacement
prevents truncated reads; competing complete saves still use the last writer.

## Rollback

Desktop retains its Node CLI during the first migration release. Set
`ZENNOTES_CLI_ENGINE=legacy` before invocation for an explicit rollback. Failed Go
commands are never retried by a second engine. The legacy path requires the app's
original Electron/resources location to remain available; AppImage extraction
paths disappear when the app exits. The persistent Go command does not have that
lifetime restriction.
