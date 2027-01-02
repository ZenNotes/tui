// Package backend is the seam that lets every zn command and the terminal UI
// work against a vault on this machine or one behind a self-hosted ZenNotes
// server: the same operations, bound either to a root on disk or to a server
// over HTTP.
package backend

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ZenNotes/tui/internal/config"
	"github.com/ZenNotes/tui/internal/remote"
)

// Kind says where a vault lives.
type Kind string

const (
	KindLocal  Kind = "local"
	KindRemote Kind = "remote"
)

// Target is which vault a command is about.
type Target struct {
	Kind Kind
	// Root is the local vault directory.
	Root string
	// Name is the saved server profile's name, "" for a bare URL.
	Name      string
	BaseURL   string
	AuthToken string
	// VaultPath and VaultName are the vault the server said it is serving,
	// from Served. A server can change its vault with nothing changing here,
	// so a target resolved from flags or config leaves them empty.
	VaultPath string
	VaultName string
}

// RemoteTokenEnv carries a server token for CI and headless use.
const RemoteTokenEnv = "ZENNOTES_REMOTE_TOKEN"

// TokenFromEnv says a token is the one in RemoteTokenEnv. That one wins over a
// saved token, so saving another does not help when a server rejects it.
func TokenFromEnv(token string) bool {
	fromEnv := strings.TrimSpace(os.Getenv(RemoteTokenEnv))
	return fromEnv != "" && token == fromEnv
}

// ResolveAuthToken picks the token, loudest first: an explicit `--token`,
// then the environment, then whatever the saved profile carries.
func ResolveAuthToken(flagToken, profileToken string) string {
	return ResolveAuthTokenFor("", flagToken, profileToken)
}

// ResolveAuthTokenFor is ResolveAuthToken with zn's own credential store in
// the chain: flag, environment, the token `zn connect` saved for the URL,
// then the desktop profile's token.
func ResolveAuthTokenFor(baseURL, flagToken, profileToken string) string {
	if explicit := strings.TrimSpace(flagToken); explicit != "" {
		return explicit
	}
	if fromEnv := strings.TrimSpace(os.Getenv(RemoteTokenEnv)); fromEnv != "" {
		return fromEnv
	}
	if baseURL != "" {
		if stored := config.LoadToken(baseURL); stored != "" {
			return stored
		}
	}
	return strings.TrimSpace(profileToken)
}

// ResolveAuthTokenForSource is the token for a server the given source
// picked. Both sources take `--token`, then the environment. Terminal mode
// then prefers the token `zn connect` saved for the URL over the desktop
// profile's. App mode keeps the desktop profile's token first and falls back
// to the saved one, because the app keeps its own copy in the OS secret
// store, where zn cannot read it: without the fallback, a desktop-managed zn
// and its `zn mcp` cannot reach the server the app is connected to at all.
// The saved token is looked up by the URL the app chose, so it can only
// authenticate that server, never pick a different one.
func ResolveAuthTokenForSource(baseURL, flagToken, profileToken, source string) string {
	if source != "app" {
		return ResolveAuthTokenFor(baseURL, flagToken, profileToken)
	}
	if token := ResolveAuthToken(flagToken, profileToken); token != "" {
		return token
	}
	if baseURL == "" {
		return ""
	}
	return config.LoadToken(baseURL)
}

// Label names a target the way Backend.Label names an open one: the
// directory, or the server's profile name and URL. Never the token.
func (t Target) Label() string {
	if t.Kind == KindRemote {
		if t.Name != "" {
			return fmt.Sprintf("%s (%s)", t.Name, t.BaseURL)
		}
		return t.BaseURL
	}
	return t.Root
}

// SameServer says two targets are the same server, whichever vault it serves.
// One that moved from its http address to its https one is still the same.
func SameServer(a, b Target) bool {
	return a.Kind == KindRemote && b.Kind == KindRemote &&
		remote.ServerKey(a.BaseURL) == remote.ServerKey(b.BaseURL)
}

// NewClient is a client for a server that keeps the server's https address
// once it has moved there from its http one (config.MoveServer).
func NewClient(baseURL, authToken string) *remote.Client {
	client := remote.NewClient(baseURL, authToken)
	// Not worth failing an answered request over: the next run asks again.
	client.OnMoved = func(from, to string) { _ = config.MoveServer(from, to, authToken) }
	return client
}

// Served is the target with the vault its server is serving right now filled
// in, one request. A local target comes back as it is.
func Served(ctx context.Context, t Target) (Target, error) {
	if t.Kind != KindRemote {
		return t, nil
	}
	info, err := NewClient(t.BaseURL, t.AuthToken).GetCurrentVault(ctx)
	if err != nil {
		return t, err
	}
	if info != nil {
		t.VaultPath, t.VaultName = info.Root, info.Name
	}
	return t, nil
}

// SameVault says two targets reach the same vault: the same server serving the
// same path as far as Served knows, or the same directory however its path is
// spelled. Tokens and names do not matter: a vault's display name can change
// in its settings, and it stays that vault.
func SameVault(a, b Target) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind == KindRemote {
		return SameServer(a, b) && a.VaultPath == b.VaultPath
	}
	if filepath.Clean(a.Root) == filepath.Clean(b.Root) {
		return true
	}
	aInfo, aErr := os.Stat(a.Root)
	bInfo, bErr := os.Stat(b.Root)
	return aErr == nil && bErr == nil && os.SameFile(aInfo, bInfo)
}

// TargetForWorkspace resolves one of zn's own saved workspaces by name.
func TargetForWorkspace(ws config.Workspaces, name, flagToken string) (Target, bool) {
	if v := ws.FindVault(name); v != nil {
		return Target{Kind: KindLocal, Root: v.Root}, true
	}
	if s := ws.FindServer(name); s != nil {
		address := s.AddressFor(name)
		return Target{Kind: KindRemote, Name: s.Name, BaseURL: address, AuthToken: ResolveAuthTokenFor(address, flagToken, "")}, true
	}
	return Target{}, false
}

var hostPortRe = regexp.MustCompile(`^[\w.-]+:\d+(/|$)`)
var httpSchemeRe = regexp.MustCompile(`(?i)^https?://`)

// LooksLikeServerURL is true for a bare URL rather than a profile name: it
// has a scheme, or looks like `host:port`.
func LooksLikeServerURL(value string) bool {
	trimmed := strings.TrimSpace(value)
	return httpSchemeRe.MatchString(trimmed) || hostPortRe.MatchString(trimmed)
}

func findProfile(profiles []config.RemoteProfile, selector string) *config.RemoteProfile {
	needle := strings.ToLower(strings.TrimSpace(selector))
	for i := range profiles {
		if strings.ToLower(profiles[i].Name) == needle {
			return &profiles[i]
		}
	}
	return nil
}

// ResolveServerTarget resolves `--server <name|url>`.
func ResolveServerTarget(selector, flagToken string) (Target, error) {
	source, err := ResolveWorkspaceSource("")
	if err != nil {
		return Target{}, err
	}
	return resolveServerTarget(selector, flagToken, source)
}

func resolveServerTarget(selector, flagToken, source string) (Target, error) {
	trimmed := strings.TrimSpace(selector)
	if trimmed == "" || trimmed == "true" {
		return Target{}, errors.New("--server needs a server name or URL, e.g. `--server home` or `--server localhost:7878`.")
	}
	ws := config.Workspaces{}
	if source == "terminal" {
		ws = config.LoadWorkspaces()
	}
	if saved := ws.FindServer(trimmed); saved != nil {
		address := saved.AddressFor(trimmed)
		return Target{Kind: KindRemote, Name: saved.Name, BaseURL: address, AuthToken: ResolveAuthTokenFor(address, flagToken, "")}, nil
	}
	profiles := config.RemoteProfiles()
	if profile := findProfile(profiles, trimmed); profile != nil {
		return Target{
			Kind:      KindRemote,
			Name:      profile.Name,
			BaseURL:   profile.BaseURL,
			AuthToken: ResolveAuthTokenForSource(profile.BaseURL, flagToken, profile.AuthToken, source),
		}, nil
	}
	if LooksLikeServerURL(trimmed) {
		base := remote.NormalizeBaseURL(trimmed)
		return Target{
			Kind:      KindRemote,
			BaseURL:   base,
			AuthToken: ResolveAuthTokenForSource(base, flagToken, "", source),
		}, nil
	}
	names := []string{}
	for _, s := range ws.Servers {
		names = append(names, s.Name)
	}
	for _, p := range profiles {
		names = append(names, p.Name)
	}
	if len(names) > 0 {
		return Target{}, fmt.Errorf("No server named %q. Known servers: %s. You can also pass a URL like localhost:7878, or run `zn connect <url>` to save one.", trimmed, strings.Join(names, ", "))
	}
	return Target{}, fmt.Errorf("No server named %q and none is saved yet. Run `zn connect <url>` once (it asks for the token), or pass a URL like localhost:7878.", trimmed)
}

// ResolveVaultTarget resolves `--vault <name|path>`: a local vault name, then
// a server profile name, then a directory path.
func ResolveVaultTarget(selector, flagToken string) (Target, error) {
	source, err := ResolveWorkspaceSource("")
	if err != nil {
		return Target{}, err
	}
	return resolveVaultTarget(selector, flagToken, source)
}

func resolveVaultTarget(selector, flagToken, source string) (Target, error) {
	trimmed := strings.TrimSpace(selector)
	if t, ok := TargetForWorkspace(config.LoadWorkspaces(), trimmed, flagToken); source == "terminal" && ok {
		return t, nil
	}
	known := config.KnownVaults()
	profiles := config.RemoteProfiles()
	localMatches := []config.KnownVault{}
	for _, v := range known {
		if strings.EqualFold(v.Name, trimmed) {
			localMatches = append(localMatches, v)
		}
	}
	profile := findProfile(profiles, trimmed)
	if len(localMatches) > 0 && profile != nil {
		return Target{}, fmt.Errorf("%q names both a local vault (%s) and a server (%s). Use --server %s for the server, or pass the local vault's path.", trimmed, localMatches[0].Root, profile.BaseURL, trimmed)
	}
	if profile != nil {
		return Target{
			Kind:      KindRemote,
			Name:      profile.Name,
			BaseURL:   profile.BaseURL,
			AuthToken: ResolveAuthTokenForSource(profile.BaseURL, flagToken, profile.AuthToken, source),
		}, nil
	}
	root, err := config.ResolveVaultRoot(trimmed)
	if err != nil {
		return Target{}, err
	}
	return Target{Kind: KindLocal, Root: root}, nil
}

// ResolveDefaultTarget is the target when nothing named one: ZENNOTES_SERVER,
// then ZENNOTES_VAULT, then the selected source's default. Terminal mode
// prefers its saved default before falling back to the desktop workspace.
func ResolveDefaultTarget(flagToken string) (Target, error) {
	source, err := ResolveWorkspaceSource("")
	if err != nil {
		return Target{}, err
	}
	return resolveDefaultTarget(flagToken, source)
}

func resolveDefaultTarget(flagToken, source string) (Target, error) {
	if envServer := strings.TrimSpace(os.Getenv("ZENNOTES_SERVER")); envServer != "" {
		return resolveServerTarget(envServer, flagToken, source)
	}
	if strings.TrimSpace(os.Getenv("ZENNOTES_VAULT")) != "" {
		root, err := config.ResolveVaultRoot("")
		if err != nil {
			return Target{}, err
		}
		return Target{Kind: KindLocal, Root: root}, nil
	}
	// zn's own default, set by `zn connect`, `zn init`, `zn use` or a switch
	// in the TUI, comes before whatever the desktop app has open.
	if ws := config.LoadWorkspaces(); source == "terminal" && strings.TrimSpace(ws.Default) != "" {
		if t, ok := TargetForWorkspace(ws, ws.Default, flagToken); ok {
			return t, nil
		}
	}
	active := config.ActiveWorkspaceFromConfig()
	if active.Kind == "remote" {
		return Target{
			Kind:      KindRemote,
			Name:      active.Name,
			BaseURL:   active.BaseURL,
			AuthToken: ResolveAuthTokenForSource(active.BaseURL, flagToken, active.AuthToken, source),
		}, nil
	}
	root, err := config.ResolveVaultRoot("")
	if err != nil {
		return Target{}, err
	}
	return Target{Kind: KindLocal, Root: root}, nil
}

// ResolveTarget is the target for one invocation. `--server` wins over
// `--vault`; with neither, the environment and selected workspace source decide.
func ResolveTarget(vaultSelector, serverSelector, flagToken string) (Target, error) {
	return ResolveTargetWithSource(vaultSelector, serverSelector, flagToken, "")
}

// ResolveTargetWithSource keeps desktop commands attached to the desktop even
// when the terminal UI remembers a different workspace. Flags and environment
// vault overrides still win. Empty source reads ZENNOTES_WORKSPACE_SOURCE.
func ResolveTargetWithSource(vaultSelector, serverSelector, flagToken, source string) (Target, error) {
	source, err := ResolveWorkspaceSource(source)
	if err != nil {
		return Target{}, err
	}
	if strings.TrimSpace(serverSelector) != "" {
		return resolveServerTarget(serverSelector, flagToken, source)
	}
	if strings.TrimSpace(vaultSelector) != "" {
		return resolveVaultTarget(vaultSelector, flagToken, source)
	}
	return resolveDefaultTarget(flagToken, source)
}

// ResolveWorkspaceSource returns app or terminal, applying the environment default.
func ResolveWorkspaceSource(source string) (string, error) {
	if source == "" {
		source = strings.TrimSpace(os.Getenv("ZENNOTES_WORKSPACE_SOURCE"))
	}
	switch source {
	case "", "terminal":
		return "terminal", nil
	case "app":
		return "app", nil
	default:
		return "", fmt.Errorf("Unknown workspace source %q; use app or terminal.", source)
	}
}

// RememberTarget makes a target zn's default for next time, saving a path
// or URL that was typed rather than picked from the list.
func RememberTarget(t Target) error {
	if t.Kind != KindLocal && t.Kind != KindRemote {
		return nil
	}
	if t.Kind == KindRemote && t.AuthToken != "" && config.LoadToken(t.BaseURL) == "" {
		_ = config.SaveToken(t.BaseURL, t.AuthToken)
	}
	return config.UpdateWorkspaces(func(ws *config.Workspaces) error {
		if t.Kind == KindLocal {
			ws.Default = ws.AddVault("", t.Root).Name
			return nil
		}
		address := t.BaseURL
		if saved := ws.FindServer(address); saved != nil && remote.HTTPSAddressFor(address) != "" && remote.HTTPSAddressFor(saved.URL) == "" {
			// Saved at https already; only `zn connect http://...` takes it back.
			address = saved.URL
		}
		ws.Default = ws.AddServer(t.Name, address).Name
		return nil
	})
}
