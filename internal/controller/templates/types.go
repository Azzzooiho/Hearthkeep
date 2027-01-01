// SPDX-License-Identifier: AGPL-3.0-or-later

// Package templates loads and validates game templates: declarative YAML
// files that describe how to install, configure, start and stop a game
// server. See docs/templates.md for the format.
package templates

import (
	"slices"
	"strings"
)

// APIVersion is the only template format version so far.
const APIVersion = "hearthkeep/v1"

// Template describes one game.
type Template struct {
	APIVersion   string       `yaml:"apiVersion" json:"-"`
	ID           string       `yaml:"id" json:"id"`
	Name         string       `yaml:"name" json:"name"`
	Summary      string       `yaml:"summary" json:"summary"`
	Description  string       `yaml:"description" json:"description"`
	Category     string       `yaml:"category" json:"category"`
	Icon         string       `yaml:"icon" json:"icon"`
	Requirements Requirements `yaml:"requirements" json:"requirements"`
	EULA         *EULA        `yaml:"eula" json:"eula,omitempty"`
	// Installer names a built-in installer (Go code) that resolves versions
	// and downloads the server. Later milestones add declarative steps.
	Installer   string       `yaml:"installer" json:"-"`
	Runtime     Runtime      `yaml:"runtime" json:"-"`
	Console     Console      `yaml:"console" json:"console"`
	Ports       []Port       `yaml:"ports" json:"ports"`
	Secrets     []Secret     `yaml:"secrets" json:"-"`
	ConfigFiles []ConfigFile `yaml:"configFiles" json:"configFiles"`
	// Files are written at install when they do not exist yet, e.g. a
	// game's default config files.
	Files []SeedFile `yaml:"files" json:"-"`
	// Upload, for games whose server files the user uploads (no public
	// download), says what to upload.
	Upload *Upload `yaml:"upload" json:"upload,omitempty"`
	// Steam, for installer steamcmd: what SteamCMD downloads.
	Steam *Steam `yaml:"steam" json:"steam,omitempty"`
	// Download, for installer download: where the server files come from.
	Download *Download `yaml:"download" json:"-"`
	// Access describes the game's allow list and permission files, edited
	// on the Players tab.
	Access *Access `yaml:"access" json:"access,omitempty"`
	// Packs, for Bedrock: where add-on packs go and which world uses them.
	Packs *Packs `yaml:"packs" json:"packs,omitempty"`
	// Worlds says where the game keeps its worlds.
	Worlds *Worlds `yaml:"worlds" json:"worlds,omitempty"`
	// Content, for racing games: where cars and tracks are uploaded.
	Content *Content `yaml:"content" json:"content,omitempty"`
	// Mods says where mods or plugins go and which sites offer them, by
	// what is installed. The first entry that fits is used.
	Mods []ModTarget `yaml:"mods" json:"mods,omitempty"`
	// Racing, for racing games: which kind of race server this is ("ac",
	// "assettoserver" or "acc"). It turns on the weekend builder, the
	// results and the championships.
	Racing string `yaml:"racing" json:"racing,omitempty"`
	// EntryList, for Assetto Corsa: the grid of cars, edited on its own tab.
	EntryList *EntryList `yaml:"entryList" json:"entryList,omitempty"`
	// Bridge, for Minecraft Java: the add-ons that let Bedrock players in.
	Bridge *Bridge `yaml:"bridge" json:"-"`
	// Tunnel: what the game needs when players come through a tunnel.
	Tunnel *Tunnel `yaml:"tunnel" json:"-"`
	Look   *Look   `yaml:"look" json:"-"`
	// ServerList, for games whose own server list shows a picture or text.
	ServerList *ServerList `yaml:"serverList" json:"-"`
	// Join explains to players how to connect.
	Join      *Join      `yaml:"join" json:"-"`
	Settings  []Setting  `yaml:"settings" json:"settings"`
	Start     Start      `yaml:"start" json:"-"`
	Lifecycle Lifecycle  `yaml:"lifecycle" json:"-"`
	Backup    BackupSpec `yaml:"backup" json:"-"`
	RCON      *RCON      `yaml:"rcon" json:"-"`
	Players   *Players   `yaml:"players" json:"-"`
	// Problems are known faults of the game, told in plain words. They
	// are looked for before the ones every game shares (CommonProblems).
	Problems []Problem `yaml:"problems" json:"-"`

	// Source is where the template was loaded from ("built-in" or a path).
	Source string `yaml:"-" json:"source"`
}

// CommunityPrefix starts the Source of templates from a GitHub repository.
const CommunityPrefix = "github.com/"

// Community says whether the template came from a GitHub repository.
func (t *Template) Community() bool { return strings.HasPrefix(t.Source, CommunityPrefix) }

// Download gets the server files from the web: either versions pinned
// here with their checksum, or the releases of a GitHub repository, whose
// checksums GitHub publishes. A template with a setting "version" lets the
// user choose; otherwise the newest version is installed.
type Download struct {
	Versions []DownloadVersion `yaml:"versions" json:"versions,omitempty"`
	GitHub   *DownloadGitHub   `yaml:"github" json:"github,omitempty"`
	// Path is where a download that is not an archive goes. Archives
	// (.zip, .tar, .tar.gz) are unpacked into the server's folder.
	Path string `yaml:"path" json:"path,omitempty"`
	// From is the only folder of the archive to unpack. It can use
	// .Install.version.
	From string `yaml:"from" json:"from,omitempty"`
	// Keep lists files an update does not overwrite.
	Keep []string `yaml:"keep" json:"keep,omitempty"`
	// Executable lists the programs among the files.
	Executable []string `yaml:"executable" json:"executable,omitempty"`
}

// DownloadVersion is one pinned version; list the newest first.
type DownloadVersion struct {
	ID           string `yaml:"id" json:"id"`
	URL          string `yaml:"url" json:"url"`
	SHA256       string `yaml:"sha256" json:"sha256"`
	Experimental bool   `yaml:"experimental" json:"experimental,omitempty"`
}

// DownloadGitHub takes the versions from a repository's releases.
type DownloadGitHub struct {
	Repo string `yaml:"repo" json:"repo"` // owner/name
	// Asset is a regular expression for the whole name of the file.
	Asset string `yaml:"asset" json:"asset"`
}

// Requirements are hints for the creation wizard.
type Requirements struct {
	MinMemoryMiB         int `yaml:"minMemoryMiB" json:"minMemoryMiB"`
	RecommendedMemoryMiB int `yaml:"recommendedMemoryMiB" json:"recommendedMemoryMiB"`
}

// EULA is a licence the user must accept before installing. Accepting it
// writes Key=Value into File (a properties file).
type EULA struct {
	Title string `yaml:"title" json:"title"`
	URL   string `yaml:"url" json:"url"`
	File  string `yaml:"file" json:"-"`
	Key   string `yaml:"key" json:"-"`
	Value string `yaml:"value" json:"-"`
}

// Runtime is the container the game runs in.
type Runtime struct {
	// Image is a template expression, e.g. "eclipse-temurin:{{ .Install.java }}-jre".
	Image   string            `yaml:"image"`
	Workdir string            `yaml:"workdir"`
	Env     map[string]string `yaml:"env"`
	Memory  MemoryRule        `yaml:"memory"`
	// Network is "" for a private network per server (the default) or
	// "host" to share the host's network: for games that advertise the
	// host's addresses to players or find LAN players by broadcast.
	Network string `yaml:"network" json:"network,omitempty"`
	// Cluster is a template expression naming a folder shared by servers
	// with the same name, mounted at /cluster (ARK cluster transfers).
	// Rendering to "" mounts nothing.
	Cluster string `yaml:"cluster" json:"-"`
}

// NetworkHost is Runtime.Network for games on the host's network.
const NetworkHost = "host"

// MemoryRule derives the container memory limit from a setting (in MiB):
// limit = value + value*OverheadPercent/100 + OverheadMiB.
type MemoryRule struct {
	Setting         string `yaml:"setting"`
	OverheadPercent int    `yaml:"overheadPercent"`
	OverheadMiB     int    `yaml:"overheadMiB"`
	// TypicalMiB is what the game really uses with a few players. Without
	// it, that is the value of the setting. The panel does not start a
	// server when less is free.
	TypicalMiB int `yaml:"typicalMiB"`
	// Compress offers the switch for compressed memory. It is for games
	// that keep much in memory they rarely touch. Java reads all of its
	// memory again and again, so there it would only cost time.
	Compress bool `yaml:"compress"`
	// Kind says how the panel learns what the game needs: "java" for
	// programs that keep all they are given, "fixed" for games that need the
	// same whatever the setting says, "" for all others. See docs/memory.md.
	Kind string `yaml:"kind"`
	// Relearn lists the settings that change how much the game needs, such
	// as its map. After a change, what was learned no longer counts.
	Relearn []string `yaml:"relearn"`
}

// Kinds of memory use.
const (
	MemoryJava  = "java"
	MemoryFixed = "fixed"
)

// Console says how commands reach the game.
type Console struct {
	// Input is "stdin", "rcon", or "none" for games without a console.
	Input string `yaml:"input" json:"input" enum:"stdin,rcon,none"`
}

// ProbeMinecraftJava asks for the server list entry, as the game does.
const ProbeMinecraftJava = "minecraft-java"

// Port is a network port the game listens on. Inside the container the
// game listens on the same number as on the host.
type Port struct {
	Name     string `yaml:"name" json:"name"`
	Label    string `yaml:"label" json:"label"`
	Protocol string `yaml:"protocol" json:"protocol" enum:"tcp,udp"`
	Default  int    `yaml:"default" json:"default"`
	// Public ports are published on the host for players. Non-public ports
	// (RCON, admin) are reachable only on the instance's private network.
	Public bool `yaml:"public" json:"public"`
	// Implied means the game assumes the default port when players do not
	// type one, so addresses are shown without it.
	Implied bool `yaml:"implied" json:"implied"`
	// Optional ports are only given to a server when a feature needs them
	// (see Bridge).
	Optional bool `yaml:"optional" json:"optional,omitempty"`
	// Probe is how to ask the game on this port whether it answers, for
	// checking connections.
	Probe string `yaml:"probe" json:"probe,omitempty" enum:"minecraft-java"`
	// OnDemand means the game opens the port only when someone joins, so a
	// closed one is no fault.
	OnDemand bool `yaml:"onDemand" json:"onDemand,omitempty"`
	// Follows names another port. The game always uses that number plus
	// one here, so nobody can choose this one.
	Follows string `yaml:"follows" json:"follows,omitempty"`
	// Tunnel says how a tunnel carries this port. Without it, a public port
	// gets a tunnel of its own.
	Tunnel      *PortTunnel `yaml:"tunnel" json:"-"`
	Description string      `yaml:"description" json:"description"`
}

// Games that tunnel providers treat in a special way.
const (
	TunnelJava    = "minecraft-java"
	TunnelBedrock = "minecraft-bedrock"
	// TunnelGeyser carries Bedrock players to a Java server.
	TunnelGeyser = "geyser"
)

// PortTunnel is how a tunnel carries a port.
type PortTunnel struct {
	// Game is one of the names above, or empty.
	Game string `yaml:"game"`
	// With names ports that the same tunnel carries: the other protocol of
	// the same number, or the number after it.
	With []string `yaml:"with"`
	// SamePort means the game tells players its port, so the server must use
	// the number that the tunnel has on the internet.
	SamePort bool `yaml:"samePort"`
	// JoinPort is what players type when the provider finds the server by
	// its name alone.
	JoinPort int `yaml:"joinPort"`
	// Experimental kinds may stop working; Untested ones were never tried
	// with a real player.
	Experimental bool `yaml:"experimental"`
	Untested     bool `yaml:"untested"`
}

// Tunnel lists settings in the game's own YAML files that depend on the
// tunnel. Keys are paths, such as "settings.connection-throttle".
type Tunnel struct {
	// Shared is for players who all seem to come from one address.
	Shared []TunnelSetting `yaml:"shared"`
	// Real is for passing on their real addresses. A server type without an
	// entry cannot do that.
	Real []TunnelSetting `yaml:"real"`
	// Geyser is for Bedrock players of a Java server.
	Geyser []TunnelSetting `yaml:"geyser"`
}

// TunnelSetting is a key that is On while it applies. Off is written once
// afterwards, unless somebody chose another value.
type TunnelSetting struct {
	Flavors []string `yaml:"flavors"`
	File    string   `yaml:"file"`
	Key     string   `yaml:"key"`
	On      string   `yaml:"on"`
	Off     string   `yaml:"off"`
}

// Secret is a random value generated per instance (e.g. an RCON password),
// stored encrypted and rendered into config files at start.
type Secret struct {
	Name   string `yaml:"name"`
	Length int    `yaml:"length"`
}

// ConfigFormats are the config file formats the panel can edit:
// "properties" (Java .properties), "ini" (keys as "SECTION.KEY") and
// "yaml" (top-level scalar keys only) and "json" (keys as a dotted path,
// e.g. "sessions.0.sessionType").
var ConfigFormats = []string{"properties", "ini", "yaml", "json"}

// TextEncodings are the encodings a new config file can be written in.
var TextEncodings = []string{"utf8", "utf8bom", "utf16le"}

// ConfigFile is a config file the panel understands.
type ConfigFile struct {
	Path   string `yaml:"path" json:"path"`
	Format string `yaml:"format" json:"format"`
	// Encoding is used when the panel creates the file (one of
	// TextEncodings, default utf8). An existing file keeps its encoding.
	Encoding string `yaml:"encoding" json:"encoding,omitempty"`
	// LockedWhileRunning says the game rewrites the file when it stops
	// (ARK does this with GameUserSettings.ini), so changes made while it
	// runs would be lost: the panel refuses them until the server stops.
	LockedWhileRunning bool `yaml:"lockedWhileRunning" json:"lockedWhileRunning,omitempty"`
	// Managed keys are rendered and written before every start.
	Managed map[string]string `yaml:"managed" json:"managedKeys"`
}

// Setting is one field of the instance's settings form.
type Setting struct {
	Key     string `yaml:"key" json:"key"`
	Label   string `yaml:"label" json:"label"`
	Group   string `yaml:"group" json:"group"`
	Type    string `yaml:"type" json:"type" enum:"string,text,int,float,bool,enum,multiselect,steamAccount"`
	Default any    `yaml:"default" json:"default"`
	// Help says in plain words what the setting does and when to change it.
	// Every setting of a built-in template has one.
	Help string `yaml:"help" json:"help,omitempty"`
	// Recommended is the value to pick when unsure. Without one it is the
	// default, except for free text, which has none.
	Recommended any `yaml:"recommended" json:"recommended,omitempty"`
	// PerServer settings belong to one server (its name, passwords, world
	// folder, accounts) and are never saved in a preset.
	PerServer bool     `yaml:"perServer" json:"perServer,omitempty"`
	Options   []Option `yaml:"options" json:"options,omitempty"`
	Min       *int64   `yaml:"min" json:"min,omitempty"`
	Max       *int64   `yaml:"max" json:"max,omitempty"`
	Pattern   string   `yaml:"pattern" json:"pattern,omitempty"`
	// Advanced settings are folded away in the form.
	Advanced bool `yaml:"advanced" json:"advanced"`
	// Reinstall settings take effect when the server is updated.
	Reinstall bool `yaml:"reinstall" json:"reinstall"`
	// When shows the setting only if other settings have one of the values.
	When map[string][]string `yaml:"when" json:"when,omitempty"`
	// Target stores the value in a config file instead of only in the panel.
	Target *Target `yaml:"target" json:"target,omitempty"`
	// Editor asks the web form for a richer editor than a text box:
	// curseforgeMods (an ordered list of CurseForge project IDs), track
	// or trackLayout (a choice of uploaded racing content).
	Editor string `yaml:"editor" json:"editor,omitempty" enum:"curseforgeMods,track,trackLayout"`
	// Suggestions are common values of a string setting, offered as a list
	// while any other value that fits the pattern can still be typed.
	Suggestions []Option `yaml:"suggestions" json:"suggestions,omitempty"`
}

// Option is a choice of an enum setting.
type Option struct {
	Value string `yaml:"value" json:"value"`
	Label string `yaml:"label" json:"label"`
	// Description says in one line what the choice is good for. Options
	// with descriptions are shown as cards.
	Description string `yaml:"description" json:"description,omitempty"`
}

// Worlds says where the game keeps its worlds, so they can be imported,
// downloaded and switched.
type Worlds struct {
	// Edition is the format of the worlds: java or bedrock (Minecraft).
	Edition string `yaml:"edition" json:"edition" enum:"java,bedrock"`
	// Dir holds the world folders; empty is the data folder.
	Dir string `yaml:"dir" json:"dir,omitempty"`
	// Setting is the setting that names the world in use.
	Setting string `yaml:"setting" json:"setting"`
	// DimensionRules are the server types whose dimensions each have their
	// own game rules (Java Edition).
	DimensionRules []string `yaml:"dimensionRules" json:"-"`
}

// Target is a key in one of the template's config files.
type Target struct {
	File string `yaml:"file" json:"file"`
	Key  string `yaml:"key" json:"key"`
}

// Start is how the game is launched.
type Start struct {
	// Command is a template expression split into words like a shell would
	// (no shell runs it).
	Command string `yaml:"command"`
	// Requires lists files that must exist before the server can start,
	// such as an uploaded server binary.
	Requires []string `yaml:"requires"`
}

// SeedFile is a file written at install if it is missing.
type SeedFile struct {
	Path    string `yaml:"path"`
	Content string `yaml:"content"`
}

// Upload describes server files the user provides.
type Upload struct {
	// Instructions explain where to find the files, in plain words.
	Instructions string `yaml:"instructions" json:"instructions"`
	// Requires lists the files that must be there (also checked at start).
	Requires []string `yaml:"requires" json:"requires"`
}

// Steam describes a download with SteamCMD.
type Steam struct {
	// App is the dedicated server's Steam app ID.
	App int `yaml:"app" json:"app"`
	// Platform forces SteamCMD's platform ("windows" for servers that only
	// exist for Windows and run under Wine or Proton).
	Platform string `yaml:"platform" json:"platform,omitempty"`
	// AccountSetting names the steamAccount setting that chooses the login.
	// Empty means an anonymous login. When the setting is empty and the
	// template has an upload section, the uploaded files are used instead.
	AccountSetting string `yaml:"accountSetting" json:"accountSetting,omitempty"`
	// BetaSetting names a setting holding a branch name.
	BetaSetting string `yaml:"betaSetting" json:"-"`
	// Validate checks every file after downloading (slower).
	Validate bool `yaml:"validate" json:"-"`
	// Remove lists files deleted after each download.
	Remove []string `yaml:"remove" json:"-"`
}

// Lifecycle describes readiness and shutdown.
type Lifecycle struct {
	// Ready is a regular expression matched against console output; the
	// instance is "running" once a line matches.
	Ready string   `yaml:"ready"`
	Stop  StopSpec `yaml:"stop"`
	// Save makes the files on disk consistent for a backup of a running
	// server. Without it, running servers are backed up as they are.
	Save *SaveSpec `yaml:"save"`
	// Broadcast is a console command that shows a message to players, with
	// {{ .Message }} for the text. Used for restart countdowns.
	Broadcast string `yaml:"broadcast"`
	// Stages are the steps of a start, in order, shown while it runs.
	Stages []Stage `yaml:"stages"`
	// Sleep, for games the panel can answer for while they are stopped.
	Sleep *Sleep `yaml:"sleep"`
}

// Stage is a step of a start. It begins when a console line matches
// Pattern, whose optional named groups "done", "total" and "percent" say
// how far it is. With Count, every line that matches it adds one to done.
type Stage struct {
	Label   string `yaml:"label"`
	Pattern string `yaml:"pattern"`
	Count   string `yaml:"count"`
}

// Sleep says on which port the panel waits for players while the server is
// asleep. The port's probe names the protocol it speaks.
type Sleep struct {
	Port string `yaml:"port"`
	// MaxPlayersSetting is the setting with the player limit, shown in the
	// server list.
	MaxPlayersSetting string `yaml:"maxPlayersSetting"`
}

// Problem is a known fault: a console line and what it means. Title and
// Fix may use the pattern's named groups as {name}.
type Problem struct {
	Pattern string `yaml:"pattern"`
	Title   string `yaml:"title"`
	Fix     string `yaml:"fix"`
	// Minor problems do not stop the server. They are shown when the line
	// appears during a start.
	Minor bool `yaml:"minor"`
}

// SaveSpec holds console commands run around a backup of a running server:
// Disable stops autosaving, Flush writes everything to disk, Enable turns
// autosaving back on (also when the backup fails). Over RCON each command
// returns when done; over stdin the panel waits FlushSeconds after Flush.
type SaveSpec struct {
	Disable      string `yaml:"disable"`
	Flush        string `yaml:"flush"`
	Enable       string `yaml:"enable"`
	FlushSeconds int    `yaml:"flushSeconds"`
	// Query, for games that hold saving instead of flushing (Bedrock), asks
	// the game which files to copy and how much of each.
	Query *SaveQuery `yaml:"query"`
}

// SaveQuery describes a "which files may I copy now?" console command. The
// panel sends Command until a line matches Ready; the next line lists
// "path:length" pairs separated by ", ", relative to Dir. Only those files,
// cut to those lengths, are copied from Dir; the rest of the data folder is
// copied as usual.
type SaveQuery struct {
	Command        string `yaml:"command"`
	Ready          string `yaml:"ready"`
	Dir            string `yaml:"dir"`
	TimeoutSeconds int    `yaml:"timeoutSeconds"`
}

// BackupSpec says what a backup leaves out.
type BackupSpec struct {
	// Exclude lists paths relative to the data folder; a trailing "/"
	// marks a folder. Globs (path.Match) are allowed.
	Exclude []string `yaml:"exclude"`
	// Program lists the game's own files that the installer puts back
	// (same pattern rules as Exclude). Backups leave them out, and a
	// restore keeps the current ones, so backups stay small.
	Program []string `yaml:"program"`
}

// Skipped is everything a backup leaves out.
func (b BackupSpec) Skipped() []string { return append(slices.Clone(b.Exclude), b.Program...) }

// StopSpec is how to stop the game cleanly.
type StopSpec struct {
	// Before lists commands sent over RCON before Command, such as a save.
	Before []string `yaml:"before"`
	// Command is written to the console. Empty sends SIGTERM.
	Command        string `yaml:"command"`
	TimeoutSeconds int    `yaml:"timeoutSeconds"`
}

// RCON says how to reach the game's RCON server.
type RCON struct {
	// Port is the name of a template port.
	Port string `yaml:"port"`
	// Secret is the name of the secret holding the password.
	Secret string `yaml:"secret"`
}

// Players says how the panel learns who is online, in one of three ways:
// an RCON command (Command and Pattern), the console log (Log), or a
// status page over HTTP (HTTP).
type Players struct {
	Command string `yaml:"command"`
	// Pattern has named groups "online", "max" and "names".
	Pattern string `yaml:"pattern"`
	// Each, instead of Pattern, is matched against every line of the
	// reply: each match is one player, named by its group "name".
	Each string `yaml:"each"`
	// MaxSetting names the setting holding the player limit (with Each).
	MaxSetting string `yaml:"maxSetting"`

	Log  *PlayersLog  `yaml:"log"`
	HTTP *PlayersHTTP `yaml:"http"`

	// Actions are console commands about one player, by name: kick, ban,
	// unban, op and deop. They use {{ .Player.Name }} or {{ .Player.ID }}.
	Actions map[string]string `yaml:"actions"`
	// NamePattern and IDPattern are what a player name and account ID must
	// look like before they are put into a command. Each is required when
	// an action uses it.
	NamePattern string `yaml:"namePattern"`
	IDPattern   string `yaml:"idPattern"`
}

// PlayerActions are the actions a template can define.
var PlayerActions = []string{"kick", "ban", "unban", "op", "deop"}

// Bridge says how players of another edition are let in: which add-ons to
// install per server type, and the optional port they listen on.
type Bridge struct {
	// Ports names optional template ports. The bridge is on when a server
	// has the first one, which is also the one players type.
	Ports  []string      `yaml:"ports"`
	Addons []BridgeAddon `yaml:"addons"`
	// Config sets keys in config files while the bridge is on.
	Config []BridgeConfig `yaml:"config"`
}

// BridgeConfig is a config file key the bridge needs.
type BridgeConfig struct {
	File string `yaml:"file"`
	Key  string `yaml:"key"`
	// On is written before every start while the bridge is on, Off once
	// when it is turned off.
	On  string `yaml:"on"`
	Off string `yaml:"off"`
}

// BridgeAddon lists the add-ons for some server types.
type BridgeAddon struct {
	Flavors []string    `yaml:"flavors"`
	Mods    []BridgeMod `yaml:"mods"`
}

// BridgeMod is a project on one of the mod sites.
type BridgeMod struct {
	Source  string `yaml:"source"`
	Project string `yaml:"project"`
	Name    string `yaml:"name"`
}

// Join is what the "How to join" page tells players.
type Join struct {
	// PasswordSetting names the setting holding the join password. The
	// page only says that there is one.
	PasswordSetting string      `yaml:"passwordSetting"`
	Guides          []JoinGuide `yaml:"guides"`
}

// JoinGuide is one way to connect, e.g. from a phone.
type JoinGuide struct {
	Title string `yaml:"title"`
	// Port is the template port players connect to. A guide for a port the
	// server does not have is left out.
	Port string `yaml:"port"`
	// Address is "" for host:port, "split" to show them apart, or "none"
	// when players look the server up by name.
	Address string `yaml:"address"`
	// Steps are template expressions; see JoinInfo. Empty ones are left out.
	Steps []string `yaml:"steps"`
}

// PlayersLog follows join and leave lines in the console. Both patterns
// have a named group "name" and may have "id" (an account ID).
type PlayersLog struct {
	Join  string `yaml:"join"`
	Leave string `yaml:"leave"`
	// Count, for games that only log how many players are online, has a
	// named group "online"; Join and Leave may then be empty.
	Count string `yaml:"count"`
	// MaxSetting names the setting holding the player limit.
	MaxSetting string `yaml:"maxSetting"`
}

// PlayersHTTP reads a JSON status page from a game port.
type PlayersHTTP struct {
	Port string `yaml:"port"`
	Path string `yaml:"path"`
	// Online and Max are top-level number fields of the JSON object.
	Online string `yaml:"online"`
	Max    string `yaml:"max"`
}

// ConfigFile returns the config file at path.
func (t *Template) ConfigFile(path string) *ConfigFile {
	for i := range t.ConfigFiles {
		if t.ConfigFiles[i].Path == path {
			return &t.ConfigFiles[i]
		}
	}
	return nil
}

// SettingByKey returns a setting.
func (t *Template) SettingByKey(key string) *Setting {
	for i := range t.Settings {
		if t.Settings[i].Key == key {
			return &t.Settings[i]
		}
	}
	return nil
}

// PortByName returns a port.
func (t *Template) PortByName(name string) *Port {
	for i := range t.Ports {
		if t.Ports[i].Name == name {
			return &t.Ports[i]
		}
	}
	return nil
}

// ConfigFileByPath returns a config file.
func (t *Template) ConfigFileByPath(p string) *ConfigFile {
	for i := range t.ConfigFiles {
		if t.ConfigFiles[i].Path == p {
			return &t.ConfigFiles[i]
		}
	}
	return nil
}

// Access names the files that say who may join and what they may do, in
// Bedrock's JSON formats: an allow list of {name, xuid,
// ignoresPlayerLimit} and permissions of {permission, xuid}.
type Access struct {
	Allowlist   *AccessFile `yaml:"allowlist" json:"allowlist,omitempty"`
	Permissions *AccessFile `yaml:"permissions" json:"permissions,omitempty"`
	// Levels are the permission values, lowest first.
	Levels []string `yaml:"levels" json:"levels,omitempty"`
	// Format is "" for Bedrock's files or "java" for Java's whitelist.json,
	// ops.json and banned-players.json, which name players by UUID.
	Format string `yaml:"format" json:"format,omitempty"`
	// Operators and Bans are only for format java.
	Operators *AccessFile `yaml:"operators" json:"-"`
	Bans      *AccessFile `yaml:"bans" json:"-"`
	// Setting is the setting that turns the allow list on.
	Setting string `yaml:"setting" json:"setting,omitempty"`
	// OnlineSetting (format java) is the setting for checking accounts;
	// while it is off, player IDs are made from the name.
	OnlineSetting string `yaml:"onlineSetting" json:"-"`
}

// AccessFormatJava is Access.Format for Minecraft Java.
const AccessFormatJava = "java"

// AccessFile is one access file and the console command that makes a
// running server read it again.
type AccessFile struct {
	Path   string `yaml:"path" json:"-"`
	Reload string `yaml:"reload" json:"-"`
}

// Packs describes Bedrock-style behaviour and resource packs: folders with
// a manifest.json, attached to a world by its world_*_packs.json files.
type Packs struct {
	BehaviorDir string `yaml:"behaviorDir" json:"-"`
	ResourceDir string `yaml:"resourceDir" json:"-"`
	WorldsDir   string `yaml:"worldsDir" json:"-"`
	// WorldSetting is the setting that holds the world's folder name.
	WorldSetting string `yaml:"worldSetting" json:"-"`
}

// ModTarget is one kind of add-on a server can load, e.g. Fabric mods in
// mods/ or Paper plugins in plugins/.
type ModTarget struct {
	// Flavors are the installed "flavor" values this entry is for; empty
	// means any.
	Flavors []string `yaml:"flavors" json:"flavors,omitempty"`
	// Dir is where the files go.
	Dir string `yaml:"dir" json:"dir"`
	// Label names the add-ons in the UI: Mods, Plugins.
	Label string `yaml:"label" json:"label"`
	// Modrinth, Hangar and CurseForge say how each site lists them.
	Modrinth   *ModrinthTarget   `yaml:"modrinth" json:"modrinth,omitempty"`
	Hangar     *HangarTarget     `yaml:"hangar" json:"hangar,omitempty"`
	CurseForge *CurseForgeTarget `yaml:"curseforge" json:"curseforge,omitempty"`
}

// ModrinthTarget is a Modrinth project type and the loaders that fit.
type ModrinthTarget struct {
	ProjectType string   `yaml:"projectType" json:"projectType"`
	Loaders     []string `yaml:"loaders" json:"loaders"`
}

// HangarTarget is a Hangar platform, e.g. PAPER.
type HangarTarget struct {
	Platform string `yaml:"platform" json:"platform"`
}

// CurseForgeTarget is a CurseForge class (6 mods, 5 Bukkit plugins) and
// mod loader type (1 Forge, 4 Fabric, 6 NeoForge; 0 for none).
type CurseForgeTarget struct {
	Class  int `yaml:"class" json:"class"`
	Loader int `yaml:"loader" json:"loader"`
}

// Content is a folder of Assetto Corsa style content: cars/<car>/ with
// skins/<skin>/, and tracks/<track>/ with optional layout folders.
type Content struct {
	Dir string `yaml:"dir" json:"-"`
}

// EntryList is an Assetto Corsa entry_list.ini ([CAR_n] sections). Saving
// it also sets the server config's car list and player limit, when named.
type EntryList struct {
	Path          string `yaml:"path" json:"-"`
	ServerConfig  string `yaml:"serverConfig" json:"-"`
	CarsKey       string `yaml:"carsKey" json:"-"`
	MaxClientsKey string `yaml:"maxClientsKey" json:"-"`
}
