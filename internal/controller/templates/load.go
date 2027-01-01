// SPDX-License-Identifier: AGPL-3.0-or-later

package templates

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"text/template"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"gopkg.in/yaml.v3"
)

var (
	repoRe    = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)
	sha256Re  = regexp.MustCompile(`^[0-9a-f]{64}$`)
	versionRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._+-]{0,63}$`)
	idRe      = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,47}$`)
	keyRe     = regexp.MustCompile(`^[a-z][a-z0-9_]{0,47}$`)
	installer = map[string]bool{"minecraft-java": true, "minecraft-bedrock": true, "assettoserver": true, "manual": true, "steamcmd": true, "download": true}
)

// Parse decodes and validates one template. Unknown fields are errors, so
// typos are caught when the template loads rather than at runtime.
func Parse(data []byte, source string) (*Template, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var t Template
	if err := dec.Decode(&t); err != nil {
		if errors.Is(err, io.EOF) {
			return nil, fmt.Errorf("%s: empty template", source)
		}
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	t.Source = source
	if err := t.Validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", source, err)
	}
	return &t, nil
}

// Validate checks a template for mistakes that would otherwise surface
// only when an instance starts.
func (t *Template) Validate() error {
	var errs []error
	bad := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }

	if t.APIVersion != APIVersion {
		bad("apiVersion must be %q", APIVersion)
	}
	if !idRe.MatchString(t.ID) {
		bad("id %q must be lowercase letters, digits and dashes", t.ID)
	}
	if t.Name == "" {
		bad("name is required")
	}
	if !installer[t.Installer] {
		bad("unknown installer %q", t.Installer)
	}
	if t.Runtime.Image == "" {
		bad("runtime.image is required")
	}
	if t.Runtime.Cluster != "" {
		if err := checkExpr(t.Runtime.Cluster); err != nil {
			bad("runtime.cluster: %v", err)
		}
	}
	if t.Runtime.Network != "" && t.Runtime.Network != NetworkHost {
		bad("runtime.network must be empty or %q", NetworkHost)
	}
	if len(t.Lifecycle.Stop.Before) > 0 && t.Console.Input != "rcon" {
		bad("lifecycle.stop.before needs console.input rcon")
	}
	switch t.Console.Input {
	case "stdin", "none":
	case "rcon":
		if t.RCON == nil {
			bad("console.input rcon needs an rcon section")
		}
	default:
		bad("console.input must be stdin, rcon or none")
	}

	ports := map[string]bool{}
	followed := map[string]bool{}
	for _, p := range t.Ports {
		if !keyRe.MatchString(p.Name) || ports[p.Name] {
			bad("port name %q is invalid or repeated", p.Name)
		}
		ports[p.Name] = true
		if p.Protocol != "tcp" && p.Protocol != "udp" {
			bad("port %s: protocol must be tcp or udp", p.Name)
		}
		if p.Default < 1 || p.Default > 65535 {
			bad("port %s: default %d out of range", p.Name, p.Default)
		}
		if p.Probe != "" && p.Probe != ProbeMinecraftJava {
			bad("port %s: unknown probe %q", p.Name, p.Probe)
		}
		if p.Follows != "" {
			// One port after an earlier one keeps the rule simple.
			if q := t.PortByName(p.Follows); q == nil || !ports[p.Follows] || q == t.PortByName(p.Name) || q.Follows != "" || q.Optional || p.Optional || followed[p.Follows] {
				bad("port %s: follows must name one earlier port that is not optional and that no other port follows", p.Name)
			}
			followed[p.Follows] = true
		}
	}
	secrets := map[string]bool{}
	for _, s := range t.Secrets {
		if !keyRe.MatchString(s.Name) || secrets[s.Name] {
			bad("secret name %q is invalid or repeated", s.Name)
		}
		secrets[s.Name] = true
		if s.Length < 12 || s.Length > 128 {
			bad("secret %s: length must be 12 to 128", s.Name)
		}
	}
	files := map[string]bool{}
	for _, f := range t.ConfigFiles {
		if f.Path == "" || path.IsAbs(f.Path) || strings.Contains(f.Path, "..") || files[f.Path] {
			bad("config file path %q is invalid or repeated", f.Path)
		}
		files[f.Path] = true
		if f.Encoding != "" && !slices.Contains(TextEncodings, f.Encoding) {
			bad("config file %s: encoding %q is not supported (%s)", f.Path, f.Encoding, strings.Join(TextEncodings, ", "))
		}
		if !slices.Contains(ConfigFormats, f.Format) {
			bad("config file %s: format %q is not supported (%s)", f.Path, f.Format, strings.Join(ConfigFormats, ", "))
		}
		for k, v := range f.Managed {
			if err := checkExpr(v); err != nil {
				bad("config file %s: managed %s: %v", f.Path, k, err)
			}
		}
	}
	safePath := func(p string) bool {
		return p != "" && !path.IsAbs(p) && !strings.Contains(p, "..") && path.Clean(p) == p
	}
	for _, f := range t.Files {
		if !safePath(f.Path) {
			bad("file path %q is invalid", f.Path)
		}
	}
	for _, p := range t.Start.Requires {
		if !safePath(p) {
			bad("start.requires path %q is invalid", p)
		}
	}
	if t.Upload != nil {
		if t.Installer != "manual" && t.Installer != "steamcmd" {
			bad("upload needs installer: manual or steamcmd")
		}
		for _, p := range t.Upload.Requires {
			if !safePath(p) {
				bad("upload.requires path %q is invalid", p)
			}
		}
	}
	if t.Installer == "manual" && t.Upload == nil {
		bad("installer manual needs an upload section")
	}
	if (t.Installer == "steamcmd") != (t.Steam != nil) {
		bad("installer steamcmd and the steam section go together")
	}
	if st := t.Steam; st != nil {
		if st.App <= 0 {
			bad("steam.app is required")
		}
		if st.Platform != "" && st.Platform != "windows" && st.Platform != "linux" {
			bad("steam.platform must be windows or linux")
		}
		for _, p := range st.Remove {
			if !safePath(p) {
				bad("steam.remove path %q is invalid", p)
			}
		}
	}

	if (t.Installer == "download") != (t.Download != nil) {
		bad("installer download and the download section go together")
	}
	if t.Download != nil {
		t.Download.validate(bad)
	}

	settings := map[string]*Setting{}
	for i := range t.Settings {
		s := &t.Settings[i]
		if !keyRe.MatchString(s.Key) || settings[s.Key] != nil {
			bad("setting key %q is invalid or repeated", s.Key)
			continue
		}
		settings[s.Key] = s
		if s.Label == "" {
			bad("setting %s: label is required", s.Key)
		}
		if s.Pattern != "" {
			if _, err := regexp.Compile(s.Pattern); err != nil {
				bad("setting %s: pattern: %v", s.Key, err)
			}
		}
		switch s.Type {
		case "string", "text", "int", "bool", "float", "steamAccount":
		case "enum", "multiselect":
			if len(s.Options) == 0 {
				bad("setting %s: %s needs options", s.Key, s.Type)
			}
		default:
			bad("setting %s: unknown type %q", s.Key, s.Type)
		}
		def, err := s.Normalize(s.Default)
		if err != nil {
			bad("setting %s: default: %v", s.Key, err)
		} else {
			s.Default = def
		}
		if err := s.fillRecommended(); err != nil {
			bad("setting %s: recommended: %v", s.Key, err)
		}
		if s.Type == "steamAccount" || passwordRe.MatchString(s.Key) || s.Target != nil && passwordRe.MatchString(s.Target.Key) {
			s.PerServer = true // passwords and accounts never go into presets
		}
		if s.Target != nil && !files[s.Target.File] {
			bad("setting %s: target file %q is not in configFiles", s.Key, s.Target.File)
		}
	}
	if st := t.Steam; st != nil {
		if k := st.AccountSetting; k != "" && (settings[k] == nil || settings[k].Type != "steamAccount") {
			bad("steam.accountSetting %q is not a steamAccount setting", k)
		}
		if k := st.BetaSetting; k != "" && settings[k] == nil {
			bad("steam.betaSetting %q is not a setting", k)
		}
	}
	for _, s := range t.Settings {
		for k, vals := range s.When {
			dep := settings[k]
			if dep == nil {
				bad("setting %s: when refers to unknown setting %q", s.Key, k)
				continue
			}
			for _, v := range vals {
				if _, err := dep.Normalize(v); err != nil {
					bad("setting %s: when %s=%q: %v", s.Key, k, v, err)
				}
			}
		}
	}
	if t.Download != nil {
		if s := settings["version"]; s != nil && (s.Type != "string" || !s.Reinstall || s.Default != "latest") {
			bad("setting version must be a string setting with reinstall and default latest")
		}
	}
	if w := t.Worlds; w != nil {
		if w.Edition != "java" && w.Edition != "bedrock" {
			bad("worlds.edition %q is not java or bedrock", w.Edition)
		}
		if w.Dir != "" && !safeRel(w.Dir) {
			bad("worlds.dir %q is invalid", w.Dir)
		}
		if s := settings[w.Setting]; s == nil || s.Type != "string" || !s.PerServer {
			bad("worlds.setting %q is not a string setting with perServer", w.Setting)
		}
	}
	if m := t.Runtime.Memory.Setting; m != "" {
		if s := settings[m]; s == nil || s.Type != "int" {
			bad("runtime.memory.setting %q must be an int setting", m)
		}
	}
	if t.EULA != nil && (t.EULA.URL == "" || (t.EULA.File == "") != (t.EULA.Key == "")) {
		bad("eula needs url, and file and key together (or neither, when the game keeps no record)")
	}
	if t.EULA != nil && !strings.HasPrefix(t.EULA.URL, "https://") {
		bad("eula.url must start with https://") // the web page links to it
	}
	if err := checkExpr(t.Runtime.Image); err != nil {
		bad("runtime.image: %v", err)
	}
	if t.Start.Command == "" {
		bad("start.command is required")
	} else if err := checkExpr(t.Start.Command); err != nil {
		bad("start.command: %v", err)
	}
	if t.Lifecycle.Ready != "" {
		if _, err := regexp.Compile(t.Lifecycle.Ready); err != nil {
			bad("lifecycle.ready: %v", err)
		}
	}
	if s := t.Lifecycle.Save; s != nil {
		switch q := s.Query; {
		case q == nil && s.Flush == "":
			bad("lifecycle.save needs flush or query")
		case q != nil:
			if q.Command == "" || q.Ready == "" || s.Disable == "" || s.Enable == "" {
				bad("lifecycle.save.query needs command and ready, and save needs disable and enable")
			}
			if _, err := regexp.Compile(q.Ready); err != nil {
				bad("lifecycle.save.query.ready: %v", err)
			}
			if c := path.Clean(q.Dir); q.Dir == "" || path.IsAbs(q.Dir) || c == "." || strings.HasPrefix(c, "..") {
				bad("lifecycle.save.query.dir %q is invalid", q.Dir)
			}
		}
	}
	if b := t.Lifecycle.Broadcast; b != "" {
		if err := checkExpr(b); err != nil {
			bad("lifecycle.broadcast: %v", err)
		}
	}
	for i, st := range t.Lifecycle.Stages {
		if st.Label == "" || st.Pattern == "" {
			bad("lifecycle.stages[%d] needs a label and a pattern", i)
		}
		for name, re := range map[string]string{"pattern": st.Pattern, "count": st.Count} {
			if _, err := regexp.Compile(re); err != nil {
				bad("lifecycle.stages[%d].%s: %v", i, name, err)
			}
		}
	}
	if len(t.Lifecycle.Stages) > 0 && t.Lifecycle.Ready == "" {
		bad("lifecycle.stages needs lifecycle.ready")
	}
	if sl := t.Lifecycle.Sleep; sl != nil {
		if p := t.PortByName(sl.Port); p == nil || !p.Public || p.Optional || p.Probe != ProbeMinecraftJava {
			bad("lifecycle.sleep.port %q must be a public port with probe %s", sl.Port, ProbeMinecraftJava)
		}
		if s := t.SettingByKey(sl.MaxPlayersSetting); sl.MaxPlayersSetting != "" && (s == nil || s.Type != "int") {
			bad("lifecycle.sleep.maxPlayersSetting %q is not a number setting", sl.MaxPlayersSetting)
		}
		if t.Players == nil {
			bad("lifecycle.sleep needs a players section")
		}
	}
	for i, p := range t.Problems {
		if err := p.validate(); err != nil {
			bad("problems[%d]: %v", i, err)
		}
	}
	if t.Runtime.Memory.TypicalMiB < 0 {
		bad("runtime.memory.typicalMiB must not be negative")
	}
	if k := t.Runtime.Memory.Kind; k != "" && k != MemoryJava && k != MemoryFixed {
		bad("runtime.memory.kind %q is not java or fixed", k)
	}
	for _, k := range t.Runtime.Memory.Relearn {
		if t.SettingByKey(k) == nil {
			bad("runtime.memory.relearn: no setting %q", k)
		}
	}
	if t.Runtime.Memory.Compress && t.Runtime.Memory.Setting == "" {
		bad("runtime.memory.compress needs a memory setting")
	}
	if a := t.Access; a != nil {
		for _, f := range []*AccessFile{a.Allowlist, a.Permissions, a.Operators, a.Bans} {
			if f != nil && !safeRel(f.Path) {
				bad("access file %q is invalid", f.Path)
			}
		}
		if a.Format != "" && a.Format != AccessFormatJava {
			bad("access.format %q is unknown", a.Format)
		}
		if (a.Operators != nil || a.Bans != nil) != (a.Format == AccessFormatJava) || (a.Permissions != nil && a.Format == AccessFormatJava) {
			bad("access: operators and bans go with format java, permissions with the other")
		}
		for _, k := range []string{a.Setting, a.OnlineSetting} {
			if s := t.SettingByKey(k); k != "" && (s == nil || s.Type != "bool") {
				bad("access: %q is not a yes/no setting", k)
			}
		}
		if a.Permissions != nil && len(a.Levels) == 0 {
			bad("access.levels is required with access.permissions")
		}
	}
	if pk := t.Packs; pk != nil {
		for _, d := range []string{pk.BehaviorDir, pk.ResourceDir, pk.WorldsDir} {
			if !safeRel(d) {
				bad("packs folder %q is invalid", d)
			}
		}
		if t.SettingByKey(pk.WorldSetting) == nil {
			bad("packs.worldSetting %q is not a setting", pk.WorldSetting)
		}
	}
	for i, mt := range t.Mods {
		if !safeRel(mt.Dir) || mt.Dir == "" || mt.Dir == "." {
			bad("mods[%d].dir %q is invalid", i, mt.Dir)
		}
		if mt.Modrinth == nil && mt.Hangar == nil && mt.CurseForge == nil {
			bad("mods[%d] names no site", i)
		}
		if mt.Modrinth != nil && mt.Modrinth.ProjectType == "" {
			bad("mods[%d].modrinth.projectType is required", i)
		}
		if mt.Label == "" {
			bad("mods[%d].label is required", i)
		}
	}
	for _, st := range t.Settings {
		switch st.Editor {
		case "", "curseforgeMods":
		case "track", "trackLayout":
			if t.Content == nil {
				bad("setting %q uses editor %q, which needs a content section", st.Key, st.Editor)
			}
		default:
			bad("setting %q has unknown editor %q", st.Key, st.Editor)
		}
		if st.Editor != "" && st.Type != "string" {
			bad("setting %q: editor %q needs type string", st.Key, st.Editor)
		}
		if len(st.Suggestions) > 0 {
			if st.Type != "string" {
				bad("setting %q: suggestions need type string", st.Key)
			}
			re, _ := regexp.Compile(st.Pattern)
			for _, o := range st.Suggestions {
				if re != nil && st.Pattern != "" && !re.MatchString(o.Value) {
					bad("setting %q: suggestion %q does not fit the pattern", st.Key, o.Value)
				}
			}
		}
	}
	if c := t.Content; c != nil && !safeRel(c.Dir) {
		bad("content.dir %q is invalid", c.Dir)
	}
	if !slices.Contains([]string{"", "ac", "assettoserver", "acc"}, t.Racing) {
		bad("racing %q is not a known kind of race server", t.Racing)
	}
	if e := t.EntryList; e != nil {
		if !safeRel(e.Path) || (e.ServerConfig != "" && !safeRel(e.ServerConfig)) {
			bad("entryList paths are invalid")
		}
		if (e.CarsKey != "" || e.MaxClientsKey != "") && e.ServerConfig == "" {
			bad("entryList.serverConfig is required with carsKey or maxClientsKey")
		}
	}
	for _, e := range t.Backup.Skipped() {
		c := strings.TrimSuffix(e, "/")
		if c == "" || path.IsAbs(c) || strings.Contains(c, "..") {
			bad("backup.exclude %q is invalid", e)
		} else if _, err := path.Match(c, ""); err != nil {
			bad("backup.exclude %q: %v", e, err)
		}
	}
	if t.RCON != nil {
		if !ports[t.RCON.Port] {
			bad("rcon.port %q is not a template port", t.RCON.Port)
		}
		if !secrets[t.RCON.Secret] {
			bad("rcon.secret %q is not a template secret", t.RCON.Secret)
		}
	}
	carried := map[string]string{}
	for _, p := range t.Ports {
		tu := p.Tunnel
		if tu == nil {
			continue
		}
		if !p.Public {
			bad("ports[%s].tunnel: only public ports can have one", p.Name)
		}
		if !slices.Contains([]string{"", TunnelJava, TunnelBedrock, TunnelGeyser}, tu.Game) {
			bad("ports[%s].tunnel: unknown game %q", p.Name, tu.Game)
		}
		if tu.JoinPort < 0 || tu.JoinPort > 65535 {
			bad("ports[%s].tunnel: joinPort is not a port", p.Name)
		}
		for _, w := range tu.With {
			o := t.PortByName(w)
			if o == nil || !o.Public || o.Tunnel != nil || o.Name == p.Name || carried[w] != "" {
				bad("ports[%s].tunnel.with: %q must be another public port without a tunnel of its own", p.Name, w)
			}
			carried[w] = p.Name
		}
	}
	if tu := t.Tunnel; tu != nil {
		for _, x := range slices.Concat(tu.Shared, tu.Real, tu.Geyser) {
			if x.Key == "" || x.On == "" || !filepath.IsLocal(x.File) || !strings.HasSuffix(x.File, ".yml") && !strings.HasSuffix(x.File, ".yaml") {
				bad("tunnel: every setting needs a YAML file, a key and a value for on")
			}
		}
	}
	if b := t.Bridge; b != nil {
		if len(b.Ports) == 0 {
			bad("bridge.ports is required")
		}
		for _, name := range b.Ports {
			if p := t.PortByName(name); p == nil || !p.Optional || !p.Public {
				bad("bridge.ports: %q must be an optional, public template port", name)
			}
		}
		for i, c := range b.Config {
			if c.Key == "" || !slices.ContainsFunc(t.ConfigFiles, func(f ConfigFile) bool { return f.Path == c.File }) {
				bad("bridge.config[%d] needs a key and one of the template's config files", i)
			}
		}
		if len(b.Addons) == 0 {
			bad("bridge.addons is required")
		}
		for i, a := range b.Addons {
			if len(a.Flavors) == 0 || len(a.Mods) == 0 {
				bad("bridge.addons[%d] needs flavors and mods", i)
			}
			for _, m := range a.Mods {
				if m.Source == "" || m.Project == "" || m.Name == "" {
					bad("bridge.addons[%d]: every mod needs source, project and name", i)
				}
			}
		}
	}
	if err := t.Look.check(); err != nil {
		bad("%v", err)
	}
	if l := t.ServerList; l != nil && l.Message != "" && !slices.ContainsFunc(t.Settings, func(s Setting) bool { return s.Key == l.Message }) {
		bad("serverList: there is no setting %q", l.Message)
	}
	if j := t.Join; j != nil {
		if k := j.PasswordSetting; k != "" && t.SettingByKey(k) == nil {
			bad("join.passwordSetting %q is not a setting", k)
		}
		for i, g := range j.Guides {
			if g.Title == "" || len(g.Steps) == 0 {
				bad("join.guides[%d] needs a title and steps", i)
			}
			if p := t.PortByName(g.Port); p == nil || !p.Public {
				bad("join.guides[%d].port %q is not a public template port", i, g.Port)
			}
			if !slices.Contains([]string{"", "split", "none"}, g.Address) {
				bad("join.guides[%d].address %q is unknown", i, g.Address)
			}
			for _, st := range g.Steps {
				if err := checkExpr(st); err != nil {
					bad("join.guides[%d]: %v", i, err)
				}
			}
		}
	}
	if p := t.Players; p != nil {
		kinds := 0
		for name, expr := range p.Actions {
			if !slices.Contains(PlayerActions, name) {
				bad("players.actions: unknown action %q", name)
			}
			if err := checkExpr(expr); err != nil {
				bad("players.actions.%s: %v", name, err)
			}
			byName, byID := strings.Contains(expr, ".Player.Name"), strings.Contains(expr, ".Player.ID")
			if !byName && !byID {
				bad("players.actions.%s must use .Player.Name or .Player.ID", name)
			}
			if (byName && p.NamePattern == "") || (byID && p.IDPattern == "") {
				bad("players.actions.%s needs players.namePattern or idPattern", name)
			}
			if t.Console.Input == "none" && t.RCON == nil {
				bad("players.actions need a console")
			}
		}
		for name, re := range map[string]string{"namePattern": p.NamePattern, "idPattern": p.IDPattern} {
			if re == "" {
				continue
			}
			if !strings.HasPrefix(re, "^") || !strings.HasSuffix(re, "$") {
				bad("players.%s must start with ^ and end with $", name)
			}
			if _, err := regexp.Compile(re); err != nil {
				bad("players.%s: %v", name, err)
			}
		}
		if p.Command != "" {
			kinds++
			if t.RCON == nil {
				bad("players.command needs an rcon section")
			}
			if p.Each != "" {
				re, err := regexp.Compile(p.Each)
				if err != nil {
					bad("players.each: %v", err)
				} else if !slices.Contains(re.SubexpNames(), "name") {
					bad("players.each needs a named group \"name\"")
				}
				if p.Pattern != "" {
					bad("players: use pattern or each, not both")
				}
				if p.MaxSetting != "" && t.SettingByKey(p.MaxSetting) == nil {
					bad("players.maxSetting %q is not a setting", p.MaxSetting)
				}
			} else if re, err := regexp.Compile(p.Pattern); err != nil {
				bad("players.pattern: %v", err)
			} else if !slices.Contains(re.SubexpNames(), "online") {
				bad("players.pattern needs a named group \"online\"")
			}
		}
		if p.Log != nil {
			kinds++
			if p.Log.Count != "" {
				re, err := regexp.Compile(p.Log.Count)
				if err != nil {
					bad("players.log.count: %v", err)
				} else if !slices.Contains(re.SubexpNames(), "online") {
					bad("players.log.count needs a named group \"online\"")
				}
			}
			for name, expr := range map[string]string{"join": p.Log.Join, "leave": p.Log.Leave} {
				if expr == "" && p.Log.Count != "" {
					continue
				}
				re, err := regexp.Compile(expr)
				if err != nil {
					bad("players.log.%s: %v", name, err)
				} else if !slices.Contains(re.SubexpNames(), "name") {
					bad("players.log.%s needs a named group \"name\"", name)
				}
			}
			if p.Log.MaxSetting != "" && t.SettingByKey(p.Log.MaxSetting) == nil {
				bad("players.log.maxSetting %q is not a setting", p.Log.MaxSetting)
			}
		}
		if p.HTTP != nil {
			kinds++
			if !ports[p.HTTP.Port] {
				bad("players.http.port %q is not a template port", p.HTTP.Port)
			}
			if !strings.HasPrefix(p.HTTP.Path, "/") || p.HTTP.Online == "" {
				bad("players.http needs a path starting with / and an online field")
			}
		}
		if kinds != 1 {
			bad("players needs exactly one of command (RCON), log or http")
		}
	}
	return errors.Join(errs...)
}

func (d *Download) validate(bad func(string, ...any)) {
	if (len(d.Versions) > 0) == (d.GitHub != nil) {
		bad("download needs either versions or github")
	}
	seen, archives := map[string]bool{}, 0
	for i, v := range d.Versions {
		if !versionRe.MatchString(v.ID) || v.ID == "latest" || seen[v.ID] {
			bad("download.versions[%d].id %q is invalid or repeated", i, v.ID)
		}
		seen[v.ID] = true
		u, err := url.Parse(v.URL)
		if err != nil || u.Scheme != "https" || u.Host == "" || u.User != nil {
			bad("download.versions[%d].url must start with https://", i)
		} else if IsArchive(u.Path) {
			archives++
		}
		if !sha256Re.MatchString(v.SHA256) {
			bad("download.versions[%d].sha256 must be the file's SHA-256 checksum, 64 lowercase hex digits", i)
		}
	}
	if d.Path != "" && !safeRel(d.Path) {
		bad("download.path %q is invalid", d.Path)
	}
	if archives < len(d.Versions) && d.Path == "" {
		bad("download.path is required for files that are not archives")
	}
	if g := d.GitHub; g != nil {
		if !repoRe.MatchString(g.Repo) {
			bad("download.github.repo %q must be owner/name", g.Repo)
		}
		if _, err := regexp.Compile(g.Asset); err != nil || g.Asset == "" {
			bad("download.github.asset must be a regular expression for the file's name")
		}
	}
	if err := checkExpr(d.From); err != nil {
		bad("download.from: %v", err)
	}
	for _, p := range slices.Concat(d.Keep, d.Executable) {
		if !safeRel(p) {
			bad("download: path %q is invalid", p)
		}
	}
}

// IsArchive says whether a download is unpacked, by its name.
func IsArchive(name string) bool {
	name = strings.ToLower(name)
	return slices.ContainsFunc([]string{".zip", ".tar", ".tar.gz", ".tgz"}, func(e string) bool { return strings.HasSuffix(name, e) })
}

func checkExpr(s string) error {
	_, err := template.New("").Funcs(funcs).Option("missingkey=error").Parse(s)
	return err
}

// Registry holds the available templates.
type Registry struct {
	mu   sync.RWMutex
	byID map[string]*Template
}

// Load reads built-in templates from builtin (one directory per template
// with a template.yaml) and then user templates from userDir, which can
// add templates or replace built-in ones with the same ID. A broken user
// template is logged and skipped; a broken built-in template is an error.
func Load(builtin fs.FS, userDir string, log *slog.Logger) (*Registry, error) {
	r := &Registry{byID: map[string]*Template{}}
	if builtin != nil {
		ents, err := fs.ReadDir(builtin, ".")
		if err != nil {
			return nil, err
		}
		for _, e := range ents {
			if !e.IsDir() {
				continue
			}
			data, err := fs.ReadFile(builtin, path.Join(e.Name(), "template.yaml"))
			if err != nil {
				continue
			}
			t, err := Parse(data, "built-in:"+e.Name())
			if err != nil {
				return nil, err
			}
			t.Source = "built-in"
			r.byID[t.ID] = t
		}
	}
	if userDir != "" {
		ents, err := os.ReadDir(userDir)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			log.Warn("cannot read user templates", "dir", userDir, "err", err)
		}
		for _, e := range ents {
			var p string
			switch {
			case e.IsDir():
				p = path.Join(userDir, e.Name(), "template.yaml")
			case strings.HasSuffix(e.Name(), ".yaml"):
				p = path.Join(userDir, e.Name())
			default:
				continue
			}
			data, err := os.ReadFile(p) //nolint:gosec // admin-controlled directory
			if err != nil {
				continue
			}
			t, err := Parse(data, p)
			if err != nil {
				log.Warn("skipping invalid user template", "err", err)
				continue
			}
			if _, ok := r.byID[t.ID]; ok {
				log.Info("user template replaces built-in template", "id", t.ID, "file", p)
			}
			r.byID[t.ID] = t
		}
	}
	return r, nil
}

// Get returns a template by ID.
func (r *Registry) Get(id string) (*Template, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	t, ok := r.byID[id]
	return t, ok
}

// Put adds a community template or replaces one. The panel's own templates
// and the ones in the templates folder cannot be replaced.
func (r *Registry) Put(t *Template) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if old := r.byID[t.ID]; old != nil && !old.Community() {
		return say.Errorf("the panel already has a template with the ID %q", t.ID)
	}
	r.byID[t.ID] = t
	return nil
}

// Remove takes a community template away.
func (r *Registry) Remove(id string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if t := r.byID[id]; t != nil && t.Community() {
		delete(r.byID, id)
	}
}

// All returns the templates sorted by category and name.
func (r *Registry) All() []*Template {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]*Template, 0, len(r.byID))
	for _, t := range r.byID {
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Category != out[j].Category {
			return out[i].Category < out[j].Category
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// safeRel reports whether p is a clean path inside the data folder.
func safeRel(p string) bool {
	c := path.Clean(p)
	return p != "" && !path.IsAbs(p) && c != "." && c != ".." && !strings.HasPrefix(c, "../")
}

var passwordRe = regexp.MustCompile(`(?i)passw|secret|token|api_?key`)

// fillRecommended checks the recommended value, or takes the default for
// settings with a limited choice.
func (s *Setting) fillRecommended() error {
	if s.Recommended == nil {
		switch s.Type {
		case "int", "float", "bool", "enum", "multiselect":
			s.Recommended = s.Default
		}
		return nil
	}
	v, err := s.Normalize(s.Recommended)
	if err == nil {
		s.Recommended = v
	}
	return err
}
