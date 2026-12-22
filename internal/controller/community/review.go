// SPDX-License-Identifier: AGPL-3.0-or-later

package community

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/azzzooiho/hearthkeep/images"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
)

// Review says what a template makes the machine do.
type Review struct {
	// Image is the container the game runs in.
	Image string `json:"image"`
	// Command starts the game inside it.
	Command     string   `json:"command"`
	HostNetwork bool     `json:"hostNetwork"`
	Ports       []string `json:"ports"`
	Downloads   []string `json:"downloads"`
	// Environment lists variables set in the container.
	Environment []string `json:"environment"`
	// Files are written into the server's folder.
	Files []string `json:"files"`
	// Warnings deserve a second look.
	Warnings []string `json:"warnings"`
}

func review(t *templates.Template) Review {
	r := Review{
		Image: t.Runtime.Image, Command: strings.TrimSpace(t.Start.Command), HostNetwork: t.Runtime.Network == templates.NetworkHost,
		Ports: []string{}, Downloads: []string{}, Environment: []string{}, Files: []string{}, Warnings: []string{},
	}
	warn := func(format string, a ...any) { r.Warnings = append(r.Warnings, fmt.Sprintf(format, a...)) }
	if r.HostNetwork {
		warn("It shares this machine's network. The game can then reach everything the machine can, including the panel and other devices in your home, and can listen on any free port.")
	}
	if !strings.HasPrefix(t.Runtime.Image, images.Prefix) && !strings.Contains(t.Runtime.Image, "@sha256:") {
		warn("Its container image is not pinned: whoever publishes %q can change what runs, without a new review here.", t.Runtime.Image)
	}
	if t.Runtime.Cluster != "" {
		warn("Servers made with it can share a folder with other servers.")
	}
	for _, p := range t.Ports {
		who := "only inside the panel"
		if p.Public {
			who = "for players"
		}
		r.Ports = append(r.Ports, fmt.Sprintf("%d/%s %s (%s)", p.Default, p.Protocol, who, p.Name))
	}
	switch t.Installer {
	case "download":
		if g := t.Download.GitHub; g != nil {
			r.Downloads = append(r.Downloads, "Releases of github.com/"+g.Repo+", files named "+g.Asset)
			warn("It installs what github.com/%s publishes, including future versions, without a new review here.", g.Repo)
		}
		for _, v := range t.Download.Versions {
			r.Downloads = append(r.Downloads, v.ID+": "+v.URL)
		}
	case "steamcmd":
		r.Downloads = append(r.Downloads, fmt.Sprintf("Steam app %d", t.Steam.App))
	case "manual":
		r.Downloads = append(r.Downloads, "Nothing: you upload the server's files")
	default:
		r.Downloads = append(r.Downloads, "The panel's own installer for "+t.Installer)
	}
	for _, k := range slices.Sorted(maps.Keys(t.Runtime.Env)) {
		r.Environment = append(r.Environment, k+"="+t.Runtime.Env[k])
	}
	for _, f := range t.Files {
		r.Files = append(r.Files, f.Path)
	}
	return r
}
