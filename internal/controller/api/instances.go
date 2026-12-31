// SPDX-License-Identifier: AGPL-3.0-or-later

package api

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/azzzooiho/hearthkeep/internal/controller/installers/gameversion"
	"github.com/azzzooiho/hearthkeep/internal/controller/installers/minecraft"
	"github.com/azzzooiho/hearthkeep/internal/controller/instances"
	"github.com/azzzooiho/hearthkeep/internal/controller/rbac"
	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// ---- views ----

// TemplateView is a game template as the creation wizard needs it.
type TemplateView struct {
	ID           string                 `json:"id"`
	Name         string                 `json:"name"`
	Summary      string                 `json:"summary"`
	Description  string                 `json:"description"`
	Category     string                 `json:"category"`
	Icon         string                 `json:"icon"`
	Source       string                 `json:"source" doc:"\"built-in\" or the file the template was loaded from"`
	Requirements templates.Requirements `json:"requirements"`
	EULA         *EULAView              `json:"eula,omitempty"`
	Console      templates.Console      `json:"console"`
	Ports        []templates.Port       `json:"ports"`
	ConfigFiles  []ConfigFileView       `json:"configFiles"`
	Settings     []templates.Setting    `json:"settings"`
	// HasVersions says GET /templates/{id}/versions lists versions.
	HasVersions bool `json:"hasVersions"`
	// Upload is set for games whose server files the user uploads.
	Upload *templates.Upload `json:"upload,omitempty"`
	// Worlds is set for games whose worlds can be imported.
	Worlds   *templates.Worlds `json:"worlds,omitempty"`
	Features FeaturesView      `json:"features"`
	Look     TemplateLookView  `json:"look"`
}

// TemplateLookView is how servers of a game look until someone changes it.
type TemplateLookView struct {
	Accent string `json:"accent" doc:"A color as #rrggbb"`
	Banner string `json:"banner" doc:"A drawn scene"`
	Icon   string `json:"icon" doc:"A drawn icon"`
}

// FeaturesView says which game-specific pages apply.
type FeaturesView struct {
	Players          bool `json:"players" doc:"Players page (/people)"`
	PlayerAccess     bool `json:"playerAccess" doc:"Bedrock's allow list and permissions (/access)"`
	Bridge           bool `json:"bridge" doc:"Can let players of another edition in (/bridge), for some server types"`
	Modpacks         bool `json:"modpacks" doc:"A new server can be made from a modpack"`
	Packs            bool `json:"packs" doc:"Bedrock add-on packs (/packs)"`
	Mods             bool `json:"mods" doc:"Mods or plugins (/mods), for some server types"`
	EntryList        bool `json:"entryList" doc:"Assetto Corsa grid (/entry-list)"`
	Worlds           bool `json:"worlds" doc:"World import and download (/worlds)"`
	Content          bool `json:"content" doc:"Car and track upload (/content)"`
	StopWhenEmpty    bool `json:"stopWhenEmpty" doc:"The server can stop when nobody plays"`
	WakeOnJoin       bool `json:"wakeOnJoin" doc:"A sleeping server can start when a player joins"`
	Gamerules        bool `json:"gamerules" doc:"Game rules can be read and changed (/gamerules)"`
	Stats            bool `json:"stats" doc:"Leaderboards (/stats)"`
	Performance      bool `json:"performance" doc:"Lag finder, making the world in advance and live map (/lag, /pregen, /map), for some server types"`
	Racing           bool `json:"racing" doc:"Race weekends, results and championships (/race-weekend, /races, /championships)"`
	Seasons          bool `json:"seasons" doc:"A season can end and a fresh world begin (/seasons)"`
	Countdown        bool `json:"countdown" doc:"Players can be warned before a restart (/countdown)"`
	CompressedMemory bool `json:"compressedMemory" doc:"The system may compress memory this game does not use"`
}

// EULAView is a licence the user must accept.
type EULAView struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

// ConfigFileView is a config file the panel understands.
type ConfigFileView struct {
	Path        string   `json:"path"`
	Format      string   `json:"format"`
	ManagedKeys []string `json:"managedKeys" doc:"Keys the panel sets before every start; edits to them are overwritten"`
}

func templateView(t *templates.Template) TemplateView {
	v := TemplateView{
		ID: t.ID, Name: t.Name, Summary: t.Summary, Description: t.Description, Category: t.Category, Icon: t.Icon,
		Source: t.Source, Requirements: t.Requirements, Console: t.Console,
		Ports: slices.DeleteFunc(slices.Clone(t.Ports), func(p templates.Port) bool { return p.Optional }), Settings: t.Settings, ConfigFiles: []ConfigFileView{},
		HasVersions: instances.HasVersions(t), Upload: t.Upload, Worlds: t.Worlds,
		Features: FeaturesView{Players: t.Players != nil, PlayerAccess: t.Access != nil && t.Access.Format == "", Bridge: t.Bridge != nil, Modpacks: t.ID == instances.ModpackTemplate, Packs: t.Packs != nil, Worlds: t.Worlds != nil, Mods: len(t.Mods) > 0, EntryList: t.EntryList != nil, Content: t.Content != nil,
			StopWhenEmpty: t.Players != nil, WakeOnJoin: t.Lifecycle.Sleep != nil, Countdown: t.Lifecycle.Broadcast != "", Gamerules: instances.HasGamerules(t), Stats: instances.HasStats(t), Seasons: instances.HasSeasons(t), Performance: instances.HasStats(t), Racing: t.Racing != "", CompressedMemory: t.Runtime.Memory.Compress},
	}
	l := templates.DefaultLook
	if t.Look != nil {
		l = *t.Look
	}
	v.Look = TemplateLookView{Accent: l.Accent, Banner: l.Banner, Icon: l.Icon}
	if v.Ports == nil {
		v.Ports = []templates.Port{}
	}
	if v.Settings == nil {
		v.Settings = []templates.Setting{}
	}
	if t.EULA != nil {
		v.EULA = &EULAView{Title: t.EULA.Title, URL: t.EULA.URL}
	}
	for _, cf := range t.ConfigFiles {
		keys := make([]string, 0, len(cf.Managed))
		for k := range cf.Managed {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		v.ConfigFiles = append(v.ConfigFiles, ConfigFileView{Path: cf.Path, Format: cf.Format, ManagedKeys: keys})
	}
	return v
}

// PortView is one of an instance's ports.
type PortView struct {
	Name     string `json:"name"`
	Label    string `json:"label"`
	Protocol string `json:"protocol" enum:"tcp,udp"`
	Port     int    `json:"port"`
	Public   bool   `json:"public" doc:"Published on the host for players; others are reachable only by the panel"`
	Standard int    `json:"standard" doc:"The game's standard port"`
	Note     string `json:"note,omitempty" doc:"Why this is not the standard port"`
	Follows  string `json:"follows,omitempty" doc:"Always the number after this port, so it cannot be chosen"`

	implied bool // players do not have to type the standard port
}

// PlayersView is the last player list.
type PlayersView struct {
	Online int       `json:"online"`
	Max    int       `json:"max"`
	Names  []string  `json:"names"`
	At     time.Time `json:"at"`
}

// UsageView is the latest resource usage.
type UsageView struct {
	CPUPercent       float64 `json:"cpuPercent" doc:"100 = one CPU core"`
	MemoryBytes      uint64  `json:"memoryBytes"`
	MemoryLimitBytes uint64  `json:"memoryLimitBytes"`
}

type usageOutput struct {
	Body struct {
		Servers map[string]UsageView `json:"servers" doc:"By server ID. Servers that do not run are left out"`
	}
}

// InstanceView is an instance and its current state.
type InstanceView struct {
	ID           string `json:"id"`
	Name         string `json:"name"`
	TemplateID   string `json:"templateId"`
	TemplateName string `json:"templateName"`
	State        string `json:"state" enum:"new,installing,install_failed,stopped,sleeping,starting,running,stopping,crashed"`
	Message      string `json:"message,omitempty" doc:"Why the instance is in its state, e.g. an install error"`
	Busy         string `json:"busy,omitempty" doc:"The operation in progress, if any"`
	Autostart    bool   `json:"autostart"`
	// RestartOnCrash restarts the server after a crash.
	RestartOnCrash bool `json:"restartOnCrash"`
	// CrashLoop is set when the server crashed too often to be restarted;
	// starting it by hand clears it.
	CrashLoop bool `json:"crashLoop"`
	// RestartAt is when a crashed server restarts automatically.
	RestartAt    *time.Time `json:"restartAt,omitempty"`
	EULAAccepted bool       `json:"eulaAccepted"`
	Ports        []PortView `json:"ports"`
	// Installed describes what is installed: flavor, version, build, java,
	// steamApp.
	Installed   map[string]string `json:"installed"`
	InstalledAt *time.Time        `json:"installedAt,omitempty"`
	StartedAt   *time.Time        `json:"startedAt,omitempty"`
	ExitCode    *int              `json:"exitCode,omitempty"`
	OOMKilled   bool              `json:"oomKilled"`
	Players     *PlayersView      `json:"players,omitempty"`
	Usage       *UsageView        `json:"usage,omitempty"`
	CreatedAt   time.Time         `json:"createdAt"`
	// Permissions lists what the signed-in user may do on this server.
	Permissions []string `json:"permissions"`
	Look        LookView `json:"look"`
	// Prompt is a question the install is waiting on, such as a Steam
	// Guard code; answer it with answerInstancePrompt.
	Prompt *PromptView `json:"prompt,omitempty"`
	// TypicalStart is how many seconds this server usually needs to start.
	TypicalStart int `json:"typicalStart,omitempty" doc:"Seconds from startedAt until players can usually join, from earlier starts. Only while starting"`
	// Progress is how far a start or install is.
	Progress *ProgressView `json:"progress,omitempty"`
	// Problem explains a crash or failed start, when the cause is known.
	Problem *ProblemView `json:"problem,omitempty"`
	// Notices are problems of this run that did not stop the server.
	Notices          []ProblemView `json:"notices"`
	StopWhenEmpty    int           `json:"stopWhenEmpty" doc:"Minutes without players after which the server stops; 0 for never"`
	WakeOnJoin       bool          `json:"wakeOnJoin" doc:"After such a stop, a known player who joins starts the server"`
	EmptyStopAt      *time.Time    `json:"emptyStopAt,omitempty" doc:"When the empty server stops if nobody joins"`
	Maintenance      bool          `json:"maintenance" doc:"Only administrators can start this server"`
	CompressedMemory bool          `json:"compressedMemory" doc:"The system may compress memory this server does not use, from its next start"`
	HomeAccess       bool          `json:"homeAccess" doc:"The game may reach the home network, past the fence"`
	HostNetwork      bool          `json:"hostNetwork" doc:"The game is on the machine's own network, so the fence cannot go around it"`
	CountdownAt      *time.Time    `json:"countdownAt,omitempty" doc:"When a restart that is counting down happens"`
	JoinRequests     int           `json:"joinRequests,omitempty" doc:"People waiting for an answer, for those who can give it"`
	Map              bool          `json:"map" doc:"The live map is on (/map)"`
}

// ProgressView is how far a start or install is.
type ProgressView struct {
	Label   string `json:"label"`
	Step    int    `json:"step,omitempty" doc:"Which step of steps this is, from 1"`
	Steps   int    `json:"steps,omitempty"`
	Done    int    `json:"done,omitempty"`
	Total   int    `json:"total,omitempty" doc:"How many things (such as mods) there are to do"`
	Percent *int   `json:"percent,omitempty"`
}

// ProblemView is a known fault in plain words.
type ProblemView struct {
	Title string `json:"title"`
	Fix   string `json:"fix"`
}

func (s *Server) instanceView(ctx context.Context, in store.Instance) InstanceView {
	m := s.d.Instances
	st := m.Status(in)
	v := InstanceView{
		ID: in.ID, Name: in.Name, TemplateID: in.TemplateID, TemplateName: in.TemplateID,
		State: string(st.State), Message: st.Message, Busy: st.Busy, Autostart: in.Autostart,
		EULAAccepted: in.EULAAcceptedAt != nil, Ports: []PortView{}, Installed: map[string]string{},
		InstalledAt: in.InstalledAt, StartedAt: st.StartedAt, ExitCode: st.ExitCode, OOMKilled: st.OOMKilled,
		CreatedAt: in.CreatedAt, Permissions: []string{},
		RestartOnCrash: in.RestartOnCrash, CrashLoop: st.CrashLoop, RestartAt: st.RestartAt,
		Notices: []ProblemView{}, StopWhenEmpty: in.StopWhenEmpty, WakeOnJoin: in.WakeOnJoin, EmptyStopAt: st.EmptyStopAt, Maintenance: in.Maintenance, CompressedMemory: in.CompressedMemory, HomeAccess: in.HomeAccess,
		CountdownAt: timeOrNil(s.d.Scheduler.RestartAt(in.ID)),
	}
	v.TypicalStart = int(st.TypicalStart / time.Second)
	if p := st.Progress; p != nil {
		v.Progress = &ProgressView{Label: p.Label, Step: p.Step, Steps: p.Steps, Done: p.Done, Total: p.Total}
		if p.Percent >= 0 {
			v.Progress.Percent = &p.Percent
		}
	}
	if p := st.Problem; p != nil {
		v.Problem = &ProblemView{Title: p.Title, Fix: p.Fix}
	}
	for _, p := range st.Notices {
		v.Notices = append(v.Notices, ProblemView{Title: p.Title, Fix: p.Fix})
	}
	if p := st.Prompt; p != nil {
		v.Prompt = &PromptView{Kind: p.Kind, Message: p.Message, Since: p.Since}
	}
	if cur := current(ctx); cur != nil {
		if set, err := s.perms(ctx, cur); err == nil {
			v.Permissions = permStrings(set.On(in.ID))
			if set.Can(in.ID, rbac.Friends) {
				v.JoinRequests, _ = s.d.Store.CountWaiting(ctx, in.ID)
			}
		}
	}
	if t, err := m.Template(in); err == nil {
		v.HostNetwork = t.Runtime.Network == templates.NetworkHost
	}
	if l, err := m.Look(ctx, in); err == nil {
		v.Look = lookView(l)
	}
	if w, err := s.d.Store.WorldMap(ctx, in.ID); err == nil {
		v.Map = w.Enabled
	}
	t, _ := m.Templates().Get(in.TemplateID)
	if t != nil {
		v.TemplateName = t.Name
	}
	for _, p := range in.Ports {
		v.Ports = append(v.Ports, portView(t, p))
	}
	for _, k := range []string{"flavor", "version", "build", "java", "steamApp"} {
		if val := in.Install[k]; val != "" {
			v.Installed[k] = val
		}
	}
	if p := st.Players; p != nil {
		v.Players = &PlayersView{Online: p.Online, Max: p.Max, Names: p.Names, At: p.At}
	}
	if u := st.Usage; u != nil {
		v.Usage = &UsageView{CPUPercent: u.CPUPercent, MemoryBytes: u.MemoryBytes, MemoryLimitBytes: u.MemoryLimit}
	}
	return v
}

// instErr maps manager errors to HTTP errors.
// plain is an error for people: without the kind of error in front of what
// it says.
func plain(err error) string {
	msg := err.Error()
	for _, k := range []error{instances.ErrInvalid, instances.ErrState, instances.ErrLookup, instances.ErrSite} {
		if rest, ok := strings.CutPrefix(msg, k.Error()+": "); ok && rest != "" {
			return strings.ToUpper(rest[:1]) + rest[1:]
		}
	}
	return msg
}

func (s *Server) instErr(err error) error {
	if err == nil {
		return nil
	}
	var pc *instances.PortConflictError
	var fe *templates.FieldError
	switch {
	case errors.As(err, &pc):
		details := make([]error, len(pc.Conflicts))
		for i, c := range pc.Conflicts {
			who := "another program on the host"
			if c.UsedBy != "" {
				who = "instance " + c.UsedBy
			}
			details[i] = &huma.ErrorDetail{
				Message:  fmt.Sprintf("port %d/%s is used by %s", c.Port, c.Protocol, who),
				Location: "body.ports." + c.Name, Value: c.Port,
			}
		}
		return huma.Error409Conflict("A port is already in use. Pick another port.", details...)
	case errors.As(err, &fe):
		var details []error
		for _, e := range unwrapAll(err) {
			if errors.As(e, &fe) {
				details = append(details, &huma.ErrorDetail{Message: fe.Err.Error(), Location: "body.settings." + fe.Key})
			}
		}
		return huma.Error422UnprocessableEntity("Some settings are not valid.", details...)
	case errors.Is(err, instances.ErrNotFound):
		return huma.Error404NotFound("instance not found")
	case errors.Is(err, instances.ErrBackupNotFound):
		return huma.Error404NotFound("backup not found")
	case errors.Is(err, instances.ErrFileMissing):
		return huma.Error404NotFound("file not found")
	case errors.Is(err, instances.ErrFileChanged):
		return problem(409, err)
	case errors.Is(err, instances.ErrNeedsConfirm), errors.Is(err, instances.ErrCheckOutdated), errors.Is(err, instances.ErrDowngrade):
		return problem(409, err)
	case errors.Is(err, instances.ErrLowMemory), errors.Is(err, instances.ErrModpackVersion):
		return problem(409, err)
	case errors.Is(err, instances.ErrBusy), errors.Is(err, instances.ErrState), errors.Is(err, instances.ErrPortConflict):
		return problem(409, err)
	case errors.Is(err, instances.ErrLookup), errors.Is(err, instances.ErrSite):
		return problem(502, err)
	case errors.Is(err, instances.ErrInvalid), errors.Is(err, instances.ErrEULARequired),
		errors.Is(err, instances.ErrUnknownTemplate), errors.Is(err, instances.ErrNotText):
		return problem(422, err)
	case errors.Is(err, instances.ErrAgent):
		s.d.Log.Error("agent error", "err", err)
		return problem(502, err)
	case errors.Is(err, context.Canceled):
		return huma.NewError(499, "request cancelled")
	}
	s.d.Log.Error("instance operation failed", "err", err)
	return huma.Error500InternalServerError("internal error")
}

func unwrapAll(err error) []error {
	if j, ok := err.(interface{ Unwrap() []error }); ok {
		var out []error
		for _, e := range j.Unwrap() {
			out = append(out, unwrapAll(e)...)
		}
		return out
	}
	return []error{err}
}

// ---- inputs and outputs ----

type idPath struct {
	ID string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
}

type instanceOutput struct {
	Body InstanceView
}

type instanceListOutput struct {
	Body struct {
		Instances []InstanceView `json:"instances"`
	}
}

type templateListOutput struct {
	Body struct {
		Templates []TemplateView `json:"templates"`
	}
}

type versionsInput struct {
	ID     string `path:"id"`
	Flavor string `query:"flavor" doc:"Server type, for templates that have several"`
}

type versionsOutput struct {
	Body *gameversion.VersionList
}

type versionDetailsInput struct {
	ID      string `path:"id"`
	Version string `path:"version" maxLength:"64" doc:"A version, or latest"`
	Flavor  string `query:"flavor" doc:"Server type, for templates that have several"`
}

type versionDetailsOutput struct {
	Body instances.VersionDetails
}

type versionCheckInput struct {
	ID      string `path:"id"`
	Version string `query:"version" maxLength:"64" doc:"A version, or latest; leave out for what the settings ask for"`
	Flavor  string `query:"flavor" maxLength:"64" doc:"Server type; leave out to keep the current one"`
}

type versionCheckOutput struct {
	Body *instances.VersionCheck
}

type changeVersionInput struct {
	ID   string `path:"id"`
	Body struct {
		Version         string `json:"version" minLength:"1" maxLength:"64" doc:"A version, or latest"`
		Flavor          string `json:"flavor,omitempty" maxLength:"64" doc:"Server type; leave out to keep the current one"`
		Confirm         string `json:"confirm" maxLength:"64" doc:"The confirm value from the version check"`
		AcceptDowngrade bool   `json:"acceptDowngrade,omitempty" doc:"Accept that worlds may not open in an older version"`
	}
}

type createInput struct {
	Body struct {
		Name       string         `json:"name" minLength:"1" maxLength:"64"`
		TemplateID string         `json:"templateId"`
		Settings   map[string]any `json:"settings,omitempty" doc:"Setting values by key; missing ones use the template default"`
		Ports      map[string]int `json:"ports,omitempty" doc:"Host ports by template port name; missing ones are picked automatically"`
		AcceptEULA bool           `json:"acceptEula,omitempty" doc:"Required when the template has a licence"`
		Autostart  bool           `json:"autostart,omitempty"`
		Modpack    *ModpackChoice `json:"modpack,omitempty" doc:"Make a server with this modpack. It decides the server type and versions"`
		LowMemory  bool           `json:"acceptLowMemory,omitempty" doc:"Install a modpack that needs more memory than there is room for"`
	}
}

type createdOutput struct {
	Location string `header:"Location"`
	Body     InstanceView
}

type patchInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Name             *string `json:"name,omitempty" minLength:"1" maxLength:"64"`
		Autostart        *bool   `json:"autostart,omitempty"`
		RestartOnCrash   *bool   `json:"restartOnCrash,omitempty" doc:"Restart the server after a crash, waiting longer each time."`
		StopWhenEmpty    *int    `json:"stopWhenEmpty,omitempty" minimum:"0" maximum:"1440" doc:"Minutes without players after which the server stops; 0 for never"`
		WakeOnJoin       *bool   `json:"wakeOnJoin,omitempty" doc:"Start the server again when a known player joins (Minecraft Java)"`
		CompressedMemory *bool   `json:"compressedMemory,omitempty" doc:"Let the system compress memory this server does not use, from its next start (ARK)"`
		HomeAccess       *bool   `json:"homeAccess,omitempty" doc:"Let the game reach the home network, past the fence (administrators only)"`
	}
}

type actionInput struct {
	ID     string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Action string `path:"action" enum:"start,stop,restart,kill,install"`
	Force  bool   `query:"force" doc:"Start or restart even when memory is short (administrators only)"`
}

type cloneInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Name string `json:"name,omitempty" maxLength:"64"`
	}
}

type settingsOutput struct {
	Body struct {
		Values     map[string]any    `json:"values"`
		FileErrors map[string]string `json:"fileErrors" doc:"Config files that could not be read, with the reason"`
	}
}

type settingsInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Values map[string]any `json:"values" doc:"Changed setting values by key"`
	}
}

type settingsSaveOutput struct {
	Body struct {
		Values          map[string]any `json:"values"`
		RestartRequired bool           `json:"restartRequired" doc:"The server is running and reads its settings at start"`
		UpdateRequired  bool           `json:"updateRequired" doc:"A setting that needs an update (e.g. version) changed"`
	}
}

type portsInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Ports map[string]int `json:"ports" doc:"Host ports by template port name"`
	}
}

type commandInput struct {
	ID   string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Body struct {
		Line string `json:"line" minLength:"1" maxLength:"4096"`
	}
}

type playersOutput struct {
	Body struct {
		Players *PlayersView `json:"players" doc:"null while the server is not running or the list is unknown"`
	}
}

type metricsInput struct {
	ID    string `path:"id" pattern:"^[a-z0-9][a-z0-9-]{0,39}$" doc:"Instance ID"`
	Range string `query:"range" enum:"1h,6h,24h,7d,30d" default:"1h"`
}

// LivePointView is a recent sample (every 5 seconds).
type LivePointView struct {
	At          time.Time `json:"at"`
	CPUPercent  float64   `json:"cpuPercent"`
	MemoryBytes uint64    `json:"memoryBytes"`
	Players     *int      `json:"players,omitempty"`
}

// MetricPointView is an aggregated sample (per minute or per hour).
type MetricPointView struct {
	At         time.Time `json:"at"`
	CPUAvg     float64   `json:"cpuAvg"`
	CPUMax     float64   `json:"cpuMax"`
	MemoryAvg  int64     `json:"memoryAvg"`
	MemoryMax  int64     `json:"memoryMax"`
	PlayersMax *int64    `json:"playersMax,omitempty"`
}

type metricsOutput struct {
	Body struct {
		Live       []LivePointView   `json:"live" doc:"The last 10 minutes, every 5 seconds"`
		Points     []MetricPointView `json:"points"`
		Resolution string            `json:"resolution" enum:"minute,hour"`
	}
}

// ---- handlers ----

func (s *Server) registerInstances(api huma.API) {
	tags := []string{"Instances"}
	reg := func(op huma.Operation) huma.Operation {
		op.Security = sessionSecurity
		if op.Tags == nil {
			op.Tags = tags
		}
		return op
	}

	huma.Register(api, reg(huma.Operation{
		OperationID: "listTemplates", Method: http.MethodGet, Path: "/templates",
		Summary: "List game templates", Tags: []string{"Templates"}, Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*templateListOutput, error) {
		if _, err := requireUser(ctx); err != nil {
			return nil, err
		}
		out := &templateListOutput{}
		out.Body.Templates = []TemplateView{}
		for _, t := range s.d.Instances.Templates().All() {
			out.Body.Templates = append(out.Body.Templates, templateView(t))
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "listTemplateVersions", Method: http.MethodGet, Path: "/templates/{id}/versions",
		Summary: "List versions a template can install", Tags: []string{"Templates"}, Errors: []int{401, 403, 404, 502},
	}), func(ctx context.Context, in *versionsInput) (*versionsOutput, error) {
		if _, err := requireUser(ctx); err != nil {
			return nil, err
		}
		t, ok := s.d.Instances.Templates().Get(in.ID)
		if !ok || !instances.HasVersions(t) {
			return nil, huma.Error404NotFound("this template has no version list")
		}
		vs, err := s.d.Instances.Versions(ctx, t, in.Flavor)
		if err != nil {
			s.d.Log.Warn("version lookup failed", "template", in.ID, "flavor", in.Flavor, "err", err)
			return nil, problem(502, say.Errorf("could not get the version list: %w", err))
		}
		return &versionsOutput{Body: vs}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "getTemplateVersion", Method: http.MethodGet, Path: "/templates/{id}/versions/{version}",
		Summary: "What installing a version means: exact build and Java version", Tags: []string{"Templates"}, Errors: []int{401, 403, 404, 502},
	}), func(ctx context.Context, in *versionDetailsInput) (*versionDetailsOutput, error) {
		if _, err := requireUser(ctx); err != nil {
			return nil, err
		}
		t, ok := s.d.Instances.Templates().Get(in.ID)
		if !ok || !instances.HasVersions(t) {
			return nil, huma.Error404NotFound("this template has no version list")
		}
		d, err := s.d.Instances.VersionDetails(ctx, t, in.Flavor, in.Version)
		if errors.Is(err, minecraft.ErrNotFound) {
			return nil, problem(404, err)
		}
		if err != nil {
			return nil, problem(502, say.Errorf("could not look up the version: %w", err))
		}
		return &versionDetailsOutput{Body: d}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "listInstances", Method: http.MethodGet, Path: "/instances",
		Summary: "List instances", Errors: []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*instanceListOutput, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		set, err := s.perms(ctx, cur)
		if err != nil {
			return nil, err
		}
		all, err := s.d.Instances.List(ctx)
		if err != nil {
			return nil, s.instErr(err)
		}
		out := &instanceListOutput{}
		out.Body.Instances = []InstanceView{}
		for _, in := range all {
			if !set.Can(in.ID, rbac.View) {
				continue
			}
			out.Body.Instances = append(out.Body.Instances, s.instanceView(ctx, in))
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "getUsage", Method: http.MethodGet, Path: "/usage",
		Summary:     "What running servers use right now",
		Description: "Measured every second. Cheap enough to ask for every second.",
		Errors:      []int{401, 403},
	}), func(ctx context.Context, _ *struct{}) (*usageOutput, error) {
		cur, err := requireUser(ctx)
		if err != nil {
			return nil, err
		}
		set, err := s.perms(ctx, cur)
		if err != nil {
			return nil, err
		}
		out := &usageOutput{}
		out.Body.Servers = map[string]UsageView{}
		for id, u := range s.d.Instances.LiveUsage() {
			if set.Can(id, rbac.View) {
				out.Body.Servers[id] = UsageView{CPUPercent: u.CPUPercent, MemoryBytes: u.MemoryBytes, MemoryLimitBytes: u.MemoryLimit}
			}
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "createInstance", Method: http.MethodPost, Path: "/instances", DefaultStatus: http.StatusCreated,
		Summary:     "Create an instance",
		Description: "Creates the instance and starts installing it. Follow progress in the console or by polling the instance.",
		Errors:      []int{401, 403, 409, 422, 502},
	}), func(ctx context.Context, in *createInput) (*createdOutput, error) {
		cur, set, err := s.authorizeGlobal(ctx, rbac.CreateInstances)
		if err != nil {
			return nil, err
		}
		if err := s.checkSteamChoice(cur, in.Body.TemplateID, nil, in.Body.Settings); err != nil {
			return nil, err
		}
		var pack *instances.ModpackRef
		if in.Body.Modpack != nil {
			r := in.Body.Modpack.ref()
			pack = &r
		}
		inst, err := s.d.Instances.Create(ctx, instances.CreateInput{
			Name: in.Body.Name, TemplateID: in.Body.TemplateID, Settings: in.Body.Settings, Ports: in.Body.Ports,
			AcceptEULA: in.Body.AcceptEULA, Autostart: in.Body.Autostart, By: cur.User.Username,
			Modpack: pack, AcceptLowMemory: in.Body.LowMemory,
		})
		if err != nil {
			return nil, s.packErr(err)
		}
		s.audit(ctx, "instance.create", "instance:"+inst.ID, map[string]any{"name": inst.Name, "template": inst.TemplateID, "eula_accepted": in.Body.AcceptEULA})
		s.grantCreator(ctx, cur, set, inst.ID)
		return &createdOutput{Location: Prefix + "/instances/" + inst.ID, Body: s.instanceView(ctx, inst)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "getInstance", Method: http.MethodGet, Path: "/instances/{id}",
		Summary: "Get an instance", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *idPath) (*instanceOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		inst, err := s.d.Instances.Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		return &instanceOutput{Body: s.instanceView(ctx, inst)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "updateInstance", Method: http.MethodPatch, Path: "/instances/{id}",
		Summary: "Rename an instance or change autostart", Errors: []int{401, 403, 404, 422},
	}), func(ctx context.Context, in *patchInput) (*instanceOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.InstanceManage); err != nil {
			return nil, err
		}
		if in.Body.HomeAccess != nil {
			if _, err := requireAdmin(ctx); err != nil {
				return nil, err
			}
			if err := s.d.Store.SetHomeAccess(ctx, in.ID, *in.Body.HomeAccess); err != nil {
				return nil, s.instErr(err)
			}
			s.d.Gate.Changed()
			s.audit(ctx, "gate.home_access", "instance:"+in.ID, map[string]any{"on": *in.Body.HomeAccess})
		}
		if in.Body.Name != nil {
			if err := s.d.Instances.Rename(ctx, in.ID, *in.Body.Name); err != nil {
				return nil, s.instErr(err)
			}
		}
		if in.Body.Autostart != nil {
			if err := s.d.Instances.SetAutostart(ctx, in.ID, *in.Body.Autostart); err != nil {
				return nil, s.instErr(err)
			}
		}
		if in.Body.RestartOnCrash != nil {
			if err := s.d.Instances.SetRestartOnCrash(ctx, in.ID, *in.Body.RestartOnCrash); err != nil {
				return nil, s.instErr(err)
			}
		}
		if in.Body.CompressedMemory != nil {
			if err := s.d.Instances.SetCompressedMemory(ctx, in.ID, *in.Body.CompressedMemory); err != nil {
				return nil, s.instErr(err)
			}
		}
		inst, err := s.d.Instances.Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		if b := in.Body; b.StopWhenEmpty != nil || b.WakeOnJoin != nil {
			minutes, wake := inst.StopWhenEmpty, inst.WakeOnJoin
			if b.StopWhenEmpty != nil {
				minutes = *b.StopWhenEmpty
			}
			if b.WakeOnJoin != nil {
				wake = *b.WakeOnJoin
			}
			if err := s.d.Instances.SetSleep(ctx, in.ID, minutes, wake); err != nil {
				return nil, s.instErr(err)
			}
			if inst, err = s.d.Instances.Get(ctx, in.ID); err != nil {
				return nil, s.instErr(err)
			}
		}
		s.audit(ctx, "instance.update", "instance:"+in.ID, map[string]any{"name": inst.Name, "autostart": inst.Autostart, "restart_on_crash": inst.RestartOnCrash,
			"stop_when_empty": inst.StopWhenEmpty, "wake_on_join": inst.WakeOnJoin, "compressed_memory": inst.CompressedMemory})
		return &instanceOutput{Body: s.instanceView(ctx, inst)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "deleteInstance", Method: http.MethodDelete, Path: "/instances/{id}", DefaultStatus: http.StatusNoContent,
		Summary: "Delete a stopped instance and all its files", Errors: []int{401, 403, 404, 409, 502},
	}), func(ctx context.Context, in *idPath) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.InstanceManage); err != nil {
			return nil, err
		}
		inst, err := s.d.Instances.Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		if err := s.d.Instances.Delete(ctx, in.ID); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.delete", "instance:"+in.ID, map[string]any{"name": inst.Name})
		return nil, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "instanceAction", Method: http.MethodPost, Path: "/instances/{id}/actions/{action}", DefaultStatus: http.StatusAccepted,
		Summary: "Start, stop, restart, kill or install/update an instance",
		Description: "Returns once the action has begun. start, stop, restart and install continue in the background: " +
			"watch the instance's state or console. When a start or restart would overload the machine's memory, the answer is " +
			"409 with a detail at location \"memory\" and one at \"memory.stop\" for each running server you may see.",
		Errors: []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *actionInput) (*instanceOutput, error) {
		need := rbac.Power
		if in.Action == "install" {
			need = rbac.InstanceManage
		}
		cur, set, err := s.authorize(ctx, in.ID, need)
		if err != nil {
			return nil, err
		}
		if in.Force && !cur.User.IsAdmin {
			return nil, huma.Error403Forbidden("only administrators can start a server when memory is short")
		}
		if cur.User.IsAdmin {
			ctx = instances.AsAdmin(ctx)
		}
		m := s.d.Instances
		switch in.Action {
		case "start":
			if in.Force {
				err = m.StartAnyway(ctx, in.ID)
			} else {
				err = m.Start(ctx, in.ID)
			}
		case "stop":
			err = m.Stop(ctx, in.ID)
		case "restart":
			if in.Force {
				err = m.RestartAnyway(ctx, in.ID)
			} else {
				err = m.Restart(ctx, in.ID)
			}
		case "kill":
			err = m.Kill(ctx, in.ID)
		case "install":
			err = m.Install(ctx, in.ID)
		}
		var me *instances.MemoryError
		if errors.As(err, &me) {
			return nil, memoryErr(me, set)
		}
		if err != nil {
			return nil, s.instErr(err)
		}
		var details map[string]any
		if in.Force {
			details = map[string]any{"force": true}
		}
		s.audit(ctx, "instance."+in.Action, "instance:"+in.ID, details)
		inst, err := m.Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		return &instanceOutput{Body: s.instanceView(ctx, inst)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "checkInstanceVersion", Method: http.MethodGet, Path: "/instances/{id}/version-check",
		Summary: "What changing an instance's version would do",
		Description: "Checks every plugin and mod against the new version and warns about older versions. Nothing is changed. " +
			"Send the answer's confirm value to changeInstanceVersion to go ahead.",
		Errors: []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *versionCheckInput) (*versionCheckOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.InstanceManage); err != nil {
			return nil, err
		}
		c, err := s.d.Instances.CheckVersion(ctx, in.ID, in.Flavor, in.Version)
		if err != nil {
			return nil, s.instErr(err)
		}
		return &versionCheckOutput{Body: c}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "changeInstanceVersion", Method: http.MethodPost, Path: "/instances/{id}/version", DefaultStatus: http.StatusAccepted,
		Summary: "Change a stopped instance's version, with its plugins",
		Description: "Does what the version check described: installs the version, updates plugins that need it and turns off those " +
			"without a version yet. If a step fails, everything goes back to how it was. Continues in the background.",
		Errors: []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *changeVersionInput) (*instanceOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.InstanceManage)
		if err != nil {
			return nil, err
		}
		c, err := s.d.Instances.ChangeVersion(ctx, in.ID, instances.ChangeRequest{
			Flavor: in.Body.Flavor, Version: in.Body.Version, Confirm: in.Body.Confirm,
			AcceptDowngrade: in.Body.AcceptDowngrade, By: cur.User.Username,
		})
		if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.version", "instance:"+in.ID, map[string]any{
			"from": strings.TrimSpace(c.From.Flavor + " " + c.From.Version), "to": strings.TrimSpace(c.To.Flavor + " " + c.To.Version),
			"downgrade": c.Downgrade,
		})
		inst, err := s.d.Instances.Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		return &instanceOutput{Body: s.instanceView(ctx, inst)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "cloneInstance", Method: http.MethodPost, Path: "/instances/{id}/clone", DefaultStatus: http.StatusCreated,
		Summary: "Copy a stopped instance, with its own ports", Errors: []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *cloneInput) (*createdOutput, error) {
		cur, set, err := s.authorize(ctx, in.ID, rbac.InstanceManage)
		if err != nil {
			return nil, err
		}
		if !set.Can("", rbac.CreateInstances) {
			return nil, problem(403, say.Errorf("you do not have the %s permission", rbac.CreateInstances))
		}
		inst, err := s.d.Instances.Clone(ctx, in.ID, in.Body.Name, cur.User.Username)
		if err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.clone", "instance:"+inst.ID, map[string]any{"from": in.ID, "name": inst.Name})
		s.grantCreator(ctx, cur, set, inst.ID)
		return &createdOutput{Location: Prefix + "/instances/" + inst.ID, Body: s.instanceView(ctx, inst)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "getInstanceSettings", Method: http.MethodGet, Path: "/instances/{id}/settings",
		Summary:     "Get an instance's settings",
		Description: "Settings stored in config files are read from the files, so changes made by hand show up here.",
		Errors:      []int{401, 403, 404, 502},
	}), func(ctx context.Context, in *idPath) (*settingsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Settings); err != nil {
			return nil, err
		}
		v, err := s.d.Instances.Settings(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		out := &settingsOutput{}
		out.Body.Values, out.Body.FileErrors = v.Values, v.FileErrors
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "updateInstanceSettings", Method: http.MethodPut, Path: "/instances/{id}/settings",
		Summary: "Change an instance's settings", Errors: []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *settingsInput) (*settingsSaveOutput, error) {
		cur, _, err := s.authorize(ctx, in.ID, rbac.Settings)
		if err != nil {
			return nil, err
		}
		inst, err := s.d.Instances.Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		if err := s.checkSteamChoice(cur, inst.TemplateID, inst.Settings, in.Body.Values); err != nil {
			return nil, err
		}
		res, err := s.d.Instances.SaveSettings(instances.WithEditor(ctx, cur.User.Username), in.ID, in.Body.Values)
		if err != nil {
			return nil, s.instErr(err)
		}
		keys := make([]string, 0, len(in.Body.Values))
		for k := range in.Body.Values {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		s.audit(ctx, "instance.settings", "instance:"+in.ID, map[string]any{"keys": keys})
		out := &settingsSaveOutput{}
		out.Body.Values, out.Body.RestartRequired, out.Body.UpdateRequired = res.Values, res.RestartRequired, res.UpdateRequired
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "updateInstancePorts", Method: http.MethodPut, Path: "/instances/{id}/ports",
		Summary: "Change a stopped instance's ports", Errors: []int{401, 403, 404, 409, 422},
	}), func(ctx context.Context, in *portsInput) (*instanceOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.Settings); err != nil {
			return nil, err
		}
		if _, err := s.d.Instances.SetPorts(ctx, in.ID, in.Body.Ports); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.ports", "instance:"+in.ID, map[string]any{"ports": in.Body.Ports})
		inst, err := s.d.Instances.Get(ctx, in.ID)
		if err != nil {
			return nil, s.instErr(err)
		}
		return &instanceOutput{Body: s.instanceView(ctx, inst)}, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "getInstancePlayers", Method: http.MethodGet, Path: "/instances/{id}/players",
		Summary: "Players online, as last read from the server", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *idPath) (*playersOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		if _, err := s.d.Instances.Get(ctx, in.ID); err != nil {
			return nil, s.instErr(err)
		}
		out := &playersOutput{}
		if p := s.d.Instances.Players(in.ID); p != nil {
			out.Body.Players = &PlayersView{Online: p.Online, Max: p.Max, Names: p.Names, At: p.At}
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "getInstanceMetrics", Method: http.MethodGet, Path: "/instances/{id}/metrics",
		Summary: "CPU, memory and player history", Errors: []int{401, 403, 404},
	}), func(ctx context.Context, in *metricsInput) (*metricsOutput, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.View); err != nil {
			return nil, err
		}
		if _, err := s.d.Instances.Get(ctx, in.ID); err != nil {
			return nil, s.instErr(err)
		}
		ranges := map[string]time.Duration{"1h": time.Hour, "6h": 6 * time.Hour, "24h": 24 * time.Hour, "7d": 7 * 24 * time.Hour, "30d": 30 * 24 * time.Hour}
		d := ranges[in.Range]
		if d == 0 {
			d = time.Hour
		}
		now := time.Now()
		pts, err := s.d.Instances.Metrics(ctx, in.ID, now.Add(-d), now)
		if err != nil {
			return nil, s.instErr(err)
		}
		out := &metricsOutput{}
		out.Body.Resolution = "minute"
		if d > 48*time.Hour {
			out.Body.Resolution = "hour"
		}
		out.Body.Live = []LivePointView{}
		for _, p := range s.d.Instances.Recent(in.ID) {
			out.Body.Live = append(out.Body.Live, LivePointView{At: p.At, CPUPercent: p.CPUPercent, MemoryBytes: p.MemoryBytes, Players: p.Players})
		}
		out.Body.Points = []MetricPointView{}
		for _, p := range pts {
			out.Body.Points = append(out.Body.Points, MetricPointView{
				At: time.Unix(p.TS, 0), CPUAvg: p.CPUAvg, CPUMax: p.CPUMax, MemoryAvg: p.MemAvg, MemoryMax: p.MemMax, PlayersMax: p.PlayersMax,
			})
		}
		return out, nil
	})

	huma.Register(api, reg(huma.Operation{
		OperationID: "sendInstanceCommand", Method: http.MethodPost, Path: "/instances/{id}/command", DefaultStatus: http.StatusNoContent,
		Summary:     "Send a console command",
		Description: "The command's output appears in the console. The console WebSocket can send commands too.",
		Errors:      []int{401, 403, 404, 409, 422, 502},
	}), func(ctx context.Context, in *commandInput) (*struct{}, error) {
		if _, _, err := s.authorize(ctx, in.ID, rbac.ConsoleWrite); err != nil {
			return nil, err
		}
		if err := s.d.Instances.SendCommand(ctx, in.ID, in.Body.Line); err != nil {
			return nil, s.instErr(err)
		}
		s.audit(ctx, "instance.command", "instance:"+in.ID, map[string]any{"command": in.Body.Line})
		return nil, nil
	})
}
