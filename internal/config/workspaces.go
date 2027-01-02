package config

import (
	"bytes"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"

	"github.com/BurntSushi/toml"

	"github.com/ZenNotes/tui/internal/remote"
)

// zn keeps its own list of vaults and servers next to config.toml, so a
// terminal user connects once and never has to open the desktop app. The
// desktop's zennotes.config.json is still read and never written; when zn
// has a default of its own, that default wins over the app's workspace.
// Server tokens live apart from the list, in a file only the user can read.

// LocalWorkspace is a vault directory zn remembers.
type LocalWorkspace struct {
	Name string `toml:"name"`
	Root string `toml:"root"`
}

// ServerWorkspace is a ZenNotes server zn remembers; its token is stored
// separately, keyed by URL.
type ServerWorkspace struct {
	Name string `toml:"name"`
	URL  string `toml:"url"`
}

// Workspaces is the content of workspaces.toml.
type Workspaces struct {
	// Default names the workspace zn uses when no flag or environment
	// variable picks one; empty means follow the desktop app.
	Default string            `toml:"default"`
	Vaults  []LocalWorkspace  `toml:"vault"`
	Servers []ServerWorkspace `toml:"server"`
	// loadErr remembers that the file on disk exists but could not be read
	// or parsed. The list is then empty, and SaveWorkspaces refuses to
	// replace the file with it: a stray edit must not cost the user every
	// saved vault and server on the next `zn connect`.
	loadErr error
}

// WorkspacesPath is where zn's vault and server list lives.
func WorkspacesPath() string { return filepath.Join(PortableConfigDir(), "workspaces.toml") }

// CredentialsPath is where server tokens live (mode 0600).
func CredentialsPath() string { return filepath.Join(PortableConfigDir(), "credentials.toml") }

// LoadWorkspaces reads the list; a missing or unreadable file is an empty
// list. LoadWorkspacesFile also reports the latter.
func LoadWorkspaces() Workspaces {
	ws, _ := LoadWorkspacesFile()
	return ws
}

// LoadWorkspacesFile reads the list and says when the file exists but
// could not be read or parsed; a missing file is simply an empty list.
func LoadWorkspacesFile() (Workspaces, error) {
	var ws Workspaces
	raw, err := os.ReadFile(WorkspacesPath())
	if errors.Is(err, os.ErrNotExist) {
		return ws, nil
	}
	if err == nil {
		_, err = toml.Decode(string(raw), &ws)
	}
	if err != nil {
		ws = Workspaces{loadErr: fmt.Errorf("%s: %w", WorkspacesPath(), err)}
		return ws, ws.loadErr
	}
	return ws, nil
}

// SaveWorkspaces writes the list atomically. A list that stands in for a
// file zn could not read is never written back over it.
func SaveWorkspaces(ws Workspaces) error {
	if ws.loadErr != nil {
		return fmt.Errorf("not saving: %v. Overwriting the file would lose the vaults and servers it lists; fix or move it, then retry.", ws.loadErr)
	}
	var buf bytes.Buffer
	buf.WriteString("# Vaults and servers zn knows. `zn connect`, `zn vault add` and `zn use` edit it.\n")
	if err := toml.NewEncoder(&buf).Encode(ws); err != nil {
		return err
	}
	return writeFileAtomic(WorkspacesPath(), buf.Bytes(), 0o644)
}

// One lock per file, held from reading it to writing it: a connection that
// finds its server at https writes both in the background (MoveServer). Code
// that needs both takes workspacesMu first.
var workspacesMu, credentialsMu sync.Mutex

// UpdateWorkspaces changes the list as it is on disk now and saves it, unless
// change fails.
func UpdateWorkspaces(change func(*Workspaces) error) error {
	workspacesMu.Lock()
	defer workspacesMu.Unlock()
	ws := LoadWorkspaces()
	if err := change(&ws); err != nil {
		return err
	}
	return SaveWorkspaces(ws)
}

type credentials struct {
	Tokens map[string]string `toml:"tokens"`
	// loadErr: see Workspaces.loadErr; a token store zn could not read is
	// never overwritten with a fresh one holding a single token.
	loadErr error
}

func loadCredentials() credentials {
	c, _ := loadCredentialsFile()
	return c
}

func loadCredentialsFile() (credentials, error) {
	c := credentials{Tokens: map[string]string{}}
	raw, err := os.ReadFile(CredentialsPath())
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err == nil {
		var md toml.MetaData
		md, err = toml.Decode(string(raw), &c)
		if err != nil {
			// Parser messages and key names can contain the token itself. Keep
			// only the location; these errors also appear in doctor output.
			var parseErr toml.ParseError
			if errors.As(err, &parseErr) {
				err = fmt.Errorf("invalid credentials TOML at line %d; fix or move the file, then retry", parseErr.Position.Line)
			} else {
				err = errors.New("invalid credentials TOML; fix or move the file, then retry")
			}
		} else {
			// The decoder silently ignores non-table values assigned to a map.
			// Treat that as a broken store instead of overwriting it as empty.
			for _, key := range md.Keys() {
				if len(key) == 1 && strings.EqualFold(key[0], "tokens") && md.Type(key...) != "Hash" {
					err = errors.New("credentials must contain a [tokens] table; fix or move the file, then retry")
					break
				}
			}
		}
	}
	if err != nil {
		c = credentials{Tokens: map[string]string{}, loadErr: fmt.Errorf("%s: %w", CredentialsPath(), err)}
		return c, c.loadErr
	}
	if c.Tokens == nil {
		c.Tokens = map[string]string{}
	}
	return c, nil
}

// CredentialsProblem says when the token store exists but cannot be read.
func CredentialsProblem() error {
	_, err := loadCredentialsFile()
	return err
}

func saveCredentials(c credentials) error {
	if c.loadErr != nil {
		return fmt.Errorf("not saving: %v. Overwriting the file would lose the other saved tokens; fix or move it, then retry.", c.loadErr)
	}
	var buf bytes.Buffer
	buf.WriteString("# Server tokens for zn, keyed by URL. Keep this file private.\n")
	if err := toml.NewEncoder(&buf).Encode(c); err != nil {
		return err
	}
	return writeFileAtomic(CredentialsPath(), buf.Bytes(), 0o600)
}

// LoadToken is the stored token for a server URL, or "". For an https address
// it also finds the one saved under the http address the server moved up from.
// Not the other way around: a token saved for https is never handed to an
// address that may answer in the clear.
func LoadToken(baseURL string) string {
	c := loadCredentials()
	for _, key := range tokenKeys(baseURL) {
		if token := strings.TrimSpace(c.Tokens[key]); token != "" {
			return token
		}
	}
	return ""
}

// SaveToken stores a server token, replacing any previous one.
func SaveToken(baseURL, token string) error {
	credentialsMu.Lock()
	defer credentialsMu.Unlock()
	c := loadCredentials()
	c.Tokens[tokenKey(baseURL)] = strings.TrimSpace(token)
	return saveCredentials(c)
}

// DeleteToken forgets a server's token, at its http address and its https one.
func DeleteToken(baseURL string) error {
	server := remote.ServerKey(baseURL)
	return deleteTokens(func(key, _ string) bool { return remote.ServerKey(key) == server })
}

// DeleteRejectedToken forgets the token a server turned away. Another one kept
// for its other address may still be good.
func DeleteRejectedToken(baseURL, token string) error {
	server := remote.ServerKey(baseURL)
	return deleteTokens(func(key, saved string) bool {
		return remote.ServerKey(key) == server && strings.TrimSpace(saved) == strings.TrimSpace(token)
	})
}

func deleteTokens(match func(key, token string) bool) error {
	credentialsMu.Lock()
	defer credentialsMu.Unlock()
	c, err := loadCredentialsFile()
	if err != nil {
		return err
	}
	found := false
	for key, token := range c.Tokens {
		if match(key, token) {
			delete(c.Tokens, key)
			found = true
		}
	}
	if !found {
		return nil
	}
	return saveCredentials(c)
}

// tokenKey is an address as credentials.toml keys it. The desktop app and its
// MCP server read and write the same keys (serverTokenKey in zn-credentials.ts).
func tokenKey(baseURL string) string {
	return strings.ToLower(strings.TrimRight(strings.TrimSpace(baseURL), "/"))
}

// tokenKeys is where the token for an address may be, the address itself
// first, then the http ones it is the https twin of.
func tokenKeys(baseURL string) []string {
	key := tokenKey(baseURL)
	keys := []string{key}
	rest, https := strings.CutPrefix(key, "https://")
	if !https {
		return keys
	}
	host, path, hasPath := strings.Cut(rest, "/")
	if hasPath {
		path = "/" + path
	}
	for _, twin := range []string{"http://" + host + path, "http://" + host + ":80" + path} {
		if remote.HTTPSAddressFor(twin) == key {
			keys = append(keys, twin)
		}
	}
	return keys
}

// MoveServer keeps the https address of a server saved at its http one, once
// it has answered there. The token is copied, not moved: one saved with
// `zn connect` stays where its owner put it, and a desktop app that still has
// the http address looks for it there. A server only the desktop app saved is
// the app's to move. accepted is the token the server just took: when that is
// the one saved for the http address, it replaces an older one left at https.
func MoveServer(from, to, accepted string) error {
	workspacesMu.Lock()
	defer workspacesMu.Unlock()
	ws, err := LoadWorkspacesFile()
	if err != nil {
		return err
	}
	moved := false
	for i := range ws.Servers {
		if tokenKey(ws.Servers[i].URL) == tokenKey(from) {
			ws.Servers[i].URL = to
			moved = true
		}
	}
	if !moved {
		return nil
	}
	if err := copyToken(from, to, accepted); err != nil {
		return err
	}
	return SaveWorkspaces(ws)
}

func copyToken(from, to, accepted string) error {
	credentialsMu.Lock()
	defer credentialsMu.Unlock()
	c := loadCredentials()
	token, old := strings.TrimSpace(c.Tokens[tokenKey(from)]), strings.TrimSpace(c.Tokens[tokenKey(to)])
	if token == "" || token == old || (old != "" && token != strings.TrimSpace(accepted)) {
		return nil
	}
	c.Tokens[tokenKey(to)] = token
	return saveCredentials(c)
}

func writeFileAtomic(path string, data []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, mode); err != nil {
		return err
	}
	if err := os.Chmod(tmp, mode); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return os.Rename(tmp, path)
}

// FindVault matches a saved vault by name (case-insensitive) or root.
func (ws Workspaces) FindVault(selector string) *LocalWorkspace {
	needle := strings.TrimSpace(selector)
	if needle == "" {
		return nil
	}
	abs, _ := filepath.Abs(ExpandHome(needle))
	for i := range ws.Vaults {
		v := &ws.Vaults[i]
		if strings.EqualFold(v.Name, needle) || (abs != "" && filepath.Clean(v.Root) == filepath.Clean(abs)) {
			return v
		}
	}
	return nil
}

// FindServer matches a saved server by name (case-insensitive) or URL. An http
// address and its https twin name the same server; an older list can have both,
// so a name comes first, then the very address.
func (ws Workspaces) FindServer(selector string) *ServerWorkspace {
	needle := strings.TrimSpace(selector)
	if needle == "" {
		return nil
	}
	for i := range ws.Servers {
		if strings.EqualFold(ws.Servers[i].Name, needle) {
			return &ws.Servers[i]
		}
	}
	for i := range ws.Servers {
		if tokenKey(ws.Servers[i].URL) == tokenKey(remote.NormalizeBaseURL(needle)) {
			return &ws.Servers[i]
		}
	}
	for i := range ws.Servers {
		s := &ws.Servers[i]
		key := remote.ServerKey(s.URL)
		if remote.HasScheme(needle) {
			if key == remote.ServerKey(needle) {
				return s
			}
		} else if key == remote.ServerKey("http://"+needle) || key == remote.ServerKey("https://"+needle) {
			return s
		}
		// A bare host names the server too: `zn use notes.example.com`.
		if u, err := url.Parse(s.URL); err == nil && (strings.EqualFold(u.Host, needle) || strings.EqualFold(u.Hostname(), needle)) {
			return s
		}
	}
	return nil
}

// AddressFor is where to reach a server that selector found: its saved
// address, or the other scheme when the selector is an address that spells one
// out. Typing https:// must not end at a saved http://, and typing http:// is
// how to reach a server that no longer has https.
func (s ServerWorkspace) AddressFor(selector string) string {
	https := func(address string) bool { return strings.HasPrefix(tokenKey(address), "https://") }
	if remote.HasScheme(selector) && https(selector) != https(s.URL) && remote.ServerKey(selector) == remote.ServerKey(s.URL) {
		return remote.NormalizeBaseURL(selector)
	}
	return s.URL
}

// Names lists every saved workspace name, vaults first.
func (ws Workspaces) Names() []string {
	out := []string{}
	for _, v := range ws.Vaults {
		out = append(out, v.Name)
	}
	for _, s := range ws.Servers {
		out = append(out, s.Name)
	}
	return out
}

// UniqueName appends 2, 3… to a name until no saved workspace carries it.
func (ws Workspaces) UniqueName(base string) string {
	taken := map[string]bool{}
	for _, n := range ws.Names() {
		taken[strings.ToLower(n)] = true
	}
	if !taken[strings.ToLower(base)] {
		return base
	}
	for n := 2; ; n++ {
		candidate := fmt.Sprintf("%s-%d", base, n)
		if !taken[strings.ToLower(candidate)] {
			return candidate
		}
	}
}

// AddVault remembers a vault directory; the same root replaces its entry.
func (ws *Workspaces) AddVault(name, root string) LocalWorkspace {
	abs, err := filepath.Abs(ExpandHome(root))
	if err == nil {
		root = abs
	}
	name = strings.TrimSpace(name)
	for i := range ws.Vaults {
		if filepath.Clean(ws.Vaults[i].Root) == filepath.Clean(root) {
			if name != "" {
				ws.rename(&ws.Vaults[i].Name, name)
			}
			return ws.Vaults[i]
		}
	}
	if name == "" {
		name = filepath.Base(root)
	}
	entry := LocalWorkspace{Name: ws.UniqueName(name), Root: root}
	ws.Vaults = append(ws.Vaults, entry)
	return entry
}

// AddServer remembers a server; the same one replaces its entry, which then
// has the address given here. Of two entries for one server the one with that
// name is meant, then the one with that address.
func (ws *Workspaces) AddServer(name, baseURL string) ServerWorkspace {
	name = strings.TrimSpace(name)
	var known *ServerWorkspace
	for i := range ws.Servers {
		s := &ws.Servers[i]
		if remote.ServerKey(s.URL) != remote.ServerKey(baseURL) {
			continue
		}
		if name != "" && strings.EqualFold(s.Name, name) {
			known = s
			break
		}
		if known == nil || (tokenKey(s.URL) == tokenKey(baseURL) && tokenKey(known.URL) != tokenKey(baseURL)) {
			known = s
		}
	}
	if known != nil {
		if tokenKey(known.URL) != tokenKey(baseURL) {
			known.URL = strings.TrimRight(baseURL, "/")
		}
		if name != "" {
			ws.rename(&known.Name, name)
		}
		return *known
	}
	if name == "" {
		name = DefaultServerName(baseURL)
	}
	entry := ServerWorkspace{Name: ws.UniqueName(name), URL: strings.TrimRight(baseURL, "/")}
	ws.Servers = append(ws.Servers, entry)
	return entry
}

// rename changes an entry's name and keeps the default pointing at it.
func (ws *Workspaces) rename(field *string, name string) {
	if strings.EqualFold(ws.Default, *field) {
		ws.Default = name
	}
	*field = name
}

// Remove forgets a workspace by name; it reports the kind removed.
func (ws *Workspaces) Remove(name string) (string, bool) {
	for i := range ws.Vaults {
		if strings.EqualFold(ws.Vaults[i].Name, name) {
			ws.Vaults = append(ws.Vaults[:i], ws.Vaults[i+1:]...)
			if strings.EqualFold(ws.Default, name) {
				ws.Default = ""
			}
			return "local", true
		}
	}
	for i := range ws.Servers {
		if strings.EqualFold(ws.Servers[i].Name, name) {
			ws.Servers = append(ws.Servers[:i], ws.Servers[i+1:]...)
			if strings.EqualFold(ws.Default, name) {
				ws.Default = ""
			}
			return "remote", true
		}
	}
	return "", false
}

// DefaultServerName names a server after its host: notes.example.com,
// or localhost for a local address.
func DefaultServerName(baseURL string) string {
	u, err := url.Parse(strings.TrimSpace(baseURL))
	if err != nil || u.Hostname() == "" {
		return "server"
	}
	return u.Hostname()
}

// ErrNoWorkspace says a name matches nothing zn saved.
var ErrNoWorkspace = errors.New("no saved vault or server has that name")

// SortedVaults returns the vaults by name, for stable listings.
func (ws Workspaces) SortedVaults() []LocalWorkspace {
	out := append([]LocalWorkspace{}, ws.Vaults...)
	sort.SliceStable(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}
