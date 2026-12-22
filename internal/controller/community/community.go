// SPDX-License-Identifier: AGPL-3.0-or-later

// Package community installs game templates from public GitHub
// repositories. A template decides which program runs on the machine, so
// nothing is installed that an admin has not seen: a repository is read at
// one exact commit, the admin reviews what each template does, and the
// panel keeps its own copy of exactly that text. Changes in the repository
// have no effect until someone reviews them again.
package community

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/say"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	"github.com/azzzooiho/hearthkeep/internal/textdiff"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

const (
	maxTemplates = 40
	maxSize      = 256 << 10
)

// Errors the API tells apart; their text is for the admin.
var (
	ErrInvalid     = errors.New("invalid")
	ErrRepo        = say.New("could not read the repository")
	ErrChanged     = say.New("this is not the text you reviewed; check the repository again")
	ErrHostNetwork = say.New("this template shares the machine's network, which needs your separate confirmation")
	ErrInUse       = say.New("servers still use this template")
	ErrNotFound    = say.New("this template is not installed")
)

var (
	repoRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]{0,38}/[A-Za-z0-9._-]{1,100}$`)
	commitRe = regexp.MustCompile(`^[0-9a-f]{40}$`)
)

// Service keeps the community templates.
type Service struct {
	Store    *store.Store
	Registry *templates.Registry
	Log      *slog.Logger
	// API and Raw are GitHub's addresses.
	API, Raw string
	Client   *http.Client

	mu sync.Mutex // one change at a time
}

// New returns a service that reads from GitHub.
func New(st *store.Store, reg *templates.Registry, log *slog.Logger) *Service {
	return &Service{Store: st, Registry: reg, Log: log, API: "https://api.github.com", Raw: "https://raw.githubusercontent.com",
		Client: &http.Client{Timeout: 20 * time.Second}}
}

// Load adds the installed templates to the registry. One that this version
// of the panel cannot read is skipped; its servers say so when used.
func (s *Service) Load(ctx context.Context) error {
	list, err := s.Store.CommunityTemplates(ctx)
	if err != nil {
		return err
	}
	for _, c := range list {
		t, err := templates.Parse([]byte(c.Content), source(c.Repo, c.Commit))
		if err == nil && t.Runtime.Network == templates.NetworkHost && !c.HostNetwork {
			err = ErrHostNetwork
		}
		if err == nil {
			err = s.Registry.Put(t)
		}
		if err != nil {
			s.Log.Warn("skipping a community template", "id", c.ID, "repo", c.Repo, "err", err)
		}
	}
	return nil
}

func source(repo, commit string) string {
	return templates.CommunityPrefix + repo + "@" + commit[:min(10, len(commit))]
}

// Found is a template in a repository.
type Found struct {
	Path string
	// Hash identifies the reviewed text.
	Hash    string
	Content string
	// Problem says why it cannot be installed; Template is nil when it
	// cannot even be read.
	Problem  string
	Template *templates.Template
	Review   Review
	// Installed is what the panel has now, when it is from here. Changes
	// are the differences to it.
	Installed *store.CommunityTemplate
	Changes   []textdiff.Line
}

// Repository is what a check found.
type Repository struct {
	Repo, Commit string
	// Date is when the commit was made.
	Date      time.Time
	Templates []Found
}

// ParseRepo accepts "owner/name" and GitHub web addresses.
func ParseRepo(s string) (string, error) {
	s = strings.TrimSpace(s)
	for _, p := range []string{"https://", "http://", "www.", "github.com/"} {
		s = strings.TrimPrefix(s, p)
	}
	s = strings.TrimSuffix(strings.TrimSuffix(s, "/"), ".git")
	if !repoRe.MatchString(s) || strings.HasSuffix(s, "/.") || strings.HasSuffix(s, "/..") {
		return "", say.Errorf("%w: enter a GitHub repository as owner/name", ErrInvalid)
	}
	return s, nil
}

func (s *Service) get(ctx context.Context, u string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", version.UserAgent())
	res, err := s.Client.Do(req)
	if err != nil {
		return nil, say.Errorf("%w: GitHub did not answer", ErrRepo)
	}
	defer func() { _ = res.Body.Close() }()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound, http.StatusConflict, http.StatusUnprocessableEntity:
		return nil, say.Errorf("%w: it does not exist, is private or is empty", ErrRepo)
	case http.StatusForbidden, http.StatusTooManyRequests:
		return nil, say.Errorf("%w: GitHub allows only a number of questions per hour; try again later", ErrRepo)
	default:
		return nil, say.Errorf("%w: GitHub answered %s", ErrRepo, res.Status)
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil {
		return nil, say.Errorf("%w: the answer was cut off", ErrRepo)
	}
	if int64(len(b)) > limit {
		return nil, say.Errorf("%w: a file is too large", ErrRepo)
	}
	return b, nil
}

func (s *Service) fetch(ctx context.Context, repo, commit, p string) (string, error) {
	b, err := s.get(ctx, s.Raw+"/"+repo+"/"+commit+"/"+(&url.URL{Path: p}).EscapedPath(), maxSize)
	return string(b), err
}

func hash(content string) string {
	h := sha256.Sum256([]byte(content))
	return hex.EncodeToString(h[:])
}

// Check reads a repository's newest commit and describes its templates:
// files named template.yaml. It changes nothing.
func (s *Service) Check(ctx context.Context, repo string) (*Repository, error) {
	repo, err := ParseRepo(repo)
	if err != nil {
		return nil, err
	}
	b, err := s.get(ctx, s.API+"/repos/"+repo+"/commits/HEAD", 8<<20)
	if err != nil {
		return nil, err
	}
	var head struct {
		SHA    string `json:"sha"`
		Commit struct {
			Committer struct {
				Date time.Time `json:"date"`
			} `json:"committer"`
		} `json:"commit"`
	}
	if err := json.Unmarshal(b, &head); err != nil || !commitRe.MatchString(head.SHA) {
		return nil, say.Errorf("%w: GitHub's answer made no sense", ErrRepo)
	}
	b, err = s.get(ctx, s.API+"/repos/"+repo+"/git/trees/"+head.SHA+"?recursive=1", 16<<20)
	if err != nil {
		return nil, err
	}
	var tree struct {
		Tree []struct {
			Path string `json:"path"`
			Mode string `json:"mode"`
			Type string `json:"type"`
		} `json:"tree"`
	}
	if err := json.Unmarshal(b, &tree); err != nil {
		return nil, say.Errorf("%w: GitHub's answer made no sense", ErrRepo)
	}
	out := &Repository{Repo: repo, Commit: head.SHA, Date: head.Commit.Committer.Date, Templates: []Found{}}
	for _, e := range tree.Tree {
		if e.Type == "blob" && strings.HasPrefix(e.Mode, "100") && path.Base(e.Path) == "template.yaml" {
			out.Templates = append(out.Templates, Found{Path: e.Path})
		}
	}
	if len(out.Templates) == 0 {
		return nil, say.Errorf("%w: it has no file named template.yaml", ErrRepo)
	}
	if len(out.Templates) > maxTemplates {
		return nil, say.Errorf("%w: it has more than %d templates", ErrRepo, maxTemplates)
	}
	installed, err := s.Store.CommunityTemplates(ctx)
	if err != nil {
		return nil, err
	}
	var (
		wg    sync.WaitGroup
		slots = make(chan struct{}, 6)
		errs  = make([]error, len(out.Templates))
	)
	for i := range out.Templates {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			f := &out.Templates[i]
			if f.Content, errs[i] = s.fetch(ctx, repo, head.SHA, f.Path); errs[i] == nil {
				s.describe(f, repo, head.SHA, installed)
			}
		})
	}
	wg.Wait()
	return out, errors.Join(errs...)
}

func (s *Service) describe(f *Found, repo, commit string, installed []store.CommunityTemplate) {
	f.Hash = hash(f.Content)
	t, err := templates.Parse([]byte(f.Content), f.Path)
	if err != nil {
		f.Problem = err.Error()
		return
	}
	t.Source = source(repo, commit)
	f.Template, f.Review = t, review(t)
	i := slices.IndexFunc(installed, func(c store.CommunityTemplate) bool { return c.ID == t.ID })
	switch {
	case i >= 0 && strings.EqualFold(installed[i].Repo, repo):
		f.Installed = &installed[i]
		f.Changes = textdiff.Diff(textdiff.Lines(installed[i].Content), textdiff.Lines(f.Content), 3)
	case i >= 0:
		f.Problem = fmt.Sprintf("You already have a template with the ID %q, from %s.", t.ID, installed[i].Repo)
	default:
		if _, ok := s.Registry.Get(t.ID); ok {
			f.Problem = fmt.Sprintf("The panel already has a template with the ID %q.", t.ID)
		}
	}
}

// InstallRequest names exactly what the admin reviewed.
type InstallRequest struct {
	Repo, Commit, Path, Hash string
	AcceptHostNetwork        bool
	By                       string
}

// Install keeps a reviewed template, or replaces an earlier version of it.
func (s *Service) Install(ctx context.Context, r InstallRequest) (*templates.Template, error) {
	repo, err := ParseRepo(r.Repo)
	if err != nil {
		return nil, err
	}
	if !commitRe.MatchString(r.Commit) || path.Base(r.Path) != "template.yaml" || path.IsAbs(r.Path) || path.Clean(r.Path) != r.Path || strings.HasPrefix(r.Path, "../") {
		return nil, say.Errorf("%w: check the repository first", ErrInvalid)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	f := Found{Path: r.Path}
	if f.Content, err = s.fetch(ctx, repo, r.Commit, r.Path); err != nil {
		return nil, err
	}
	installed, err := s.Store.CommunityTemplates(ctx)
	if err != nil {
		return nil, err
	}
	s.describe(&f, repo, r.Commit, installed)
	if f.Hash != r.Hash {
		return nil, ErrChanged
	}
	if f.Problem != "" {
		return nil, fmt.Errorf("%w: %s", ErrInvalid, f.Problem)
	}
	host := f.Template.Runtime.Network == templates.NetworkHost
	if host && !r.AcceptHostNetwork {
		return nil, ErrHostNetwork
	}
	if err := s.Store.PutCommunityTemplate(ctx, store.CommunityTemplate{
		ID: f.Template.ID, Repo: repo, Commit: r.Commit, Path: r.Path, Content: f.Content, HostNetwork: host,
		InstalledBy: r.By, InstalledAt: time.Now(),
	}); err != nil {
		return nil, err
	}
	return f.Template, s.Registry.Put(f.Template)
}

// Remove deletes a template no server uses.
func (s *Service) Remove(ctx context.Context, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	list, err := s.Store.Instances(ctx)
	if err != nil {
		return err
	}
	var names []string
	for _, in := range list {
		if in.TemplateID == id {
			names = append(names, in.Name)
		}
	}
	installed, err := s.Store.CommunityTemplates(ctx)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(installed, func(c store.CommunityTemplate) bool { return c.ID == id }) {
		return ErrNotFound
	}
	if len(names) > 0 {
		return fmt.Errorf("%w: %s", ErrInUse, strings.Join(names, ", "))
	}
	if err := s.Store.DeleteCommunityTemplate(ctx, id); err != nil {
		return err
	}
	s.Registry.Remove(id)
	return nil
}
