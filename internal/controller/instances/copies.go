// SPDX-License-Identifier: AGPL-3.0-or-later

package instances

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"time"

	"connectrpc.com/connect"

	"github.com/azzzooiho/hearthkeep/internal/controller/store"
	"github.com/azzzooiho/hearthkeep/internal/controller/templates"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/say"
)

// Second copies of backups, on a disk of their own. The disk is the only
// record of what is on it: every copy has a note that explains it, so a new
// panel can bring servers back from the disk alone.

// Panel settings for copies.
const (
	settingCopies       = "backup_copies"        // "", "on" or "off"
	settingCopiesKeep   = "backup_copies_keep"   // CopyRules as JSON
	settingCopiesTold   = "backup_copies_told"   // the problem that was reported
	settingBringBack    = "bring_back:"          // + instance ID: a CopyRef as JSON
	copyEvery           = 5 * time.Minute        // how often the disk is looked at
	copyRetry           = time.Hour              // after a backup could not be copied
	copyMissingFor      = 10 * time.Minute       // before a missing disk is a problem
	copyInfoVersion     = 1                      // of copyInfo
	auditCopyProblem    = "backup.copy_problem"  // details: problem
	auditCopyWorksAgain = "backup.copy_ok_again" // after a problem
)

// Copy problems.
const (
	CopyMissing = "missing" // the disk was there and is not any more
	CopyBroken  = "broken"  // the disk is there but refuses to work
	CopyFull    = "full"
	CopyFailed  = "failed" // one backup could not be copied
)

// CopyRules say how many copies of each server are kept on the disk.
type CopyRules struct {
	KeepLast  int `json:"keepLast"`
	KeepDaily int `json:"keepDaily"`
}

// DefaultCopyRules keep more than the panel's own disk does.
var DefaultCopyRules = CopyRules{KeepLast: 10, KeepDaily: 30}

// copyInfo is the note next to each copy. Fields are only ever added.
type copyInfo struct {
	Version int        `json:"version"`
	Server  copyServer `json:"server"`
	Backup  copyBackup `json:"backup"`
}

type copyServer struct {
	Name            string            `json:"name"`
	Template        string            `json:"template"`
	Settings        map[string]any    `json:"settings"`
	Install         map[string]string `json:"install"`
	Ports           map[string]int    `json:"ports"`
	Public          []string          `json:"publicPorts"`
	BackupKeepLast  int               `json:"backupKeepLast"`
	BackupKeepDaily int               `json:"backupKeepDaily"`
}

type copyBackup struct {
	Kind      string    `json:"kind"`
	Note      string    `json:"note"`
	Files     int64     `json:"files"`
	Bytes     int64     `json:"bytes"`
	Size      int64     `json:"size"`
	SHA256    string    `json:"sha256"`
	Pinned    bool      `json:"pinned"`
	CreatedBy string    `json:"createdBy"`
	CreatedAt time.Time `json:"createdAt"`
}

// diskCopy is one copy on the disk.
type diskCopy struct {
	store.Backup
	server copyServer
}

// copyState is what the panel knows about the disk; guarded by Manager.mu.
type copyState struct {
	disk    *agentv1.GetCopyDiskResponse
	copies  []diskCopy
	missing time.Time // since when, with copies turned on
	copying string    // instance ID
	problem string
	detail  string
	waiting int
	failed  map[string]time.Time // backup ID: when copying it failed
}

// CopyStatus is the state of the backup disk.
type CopyStatus struct {
	Enabled bool
	// State is absent, ready or failed.
	State       string
	Total, Free uint64
	Rules       CopyRules
	Problem     string
	Detail      string
	// Copying is the name of the server whose backup is being copied, and
	// Waiting how many backups still have to be.
	Copying string
	Waiting int
	Servers []CopiedServer
}

// CopiedServer is a server with copies on the disk.
type CopiedServer struct {
	ID, Name, Template string
	// Known is true for servers this panel has.
	Known  bool
	Copies int
	Size   int64
	Newest time.Time
}

func (m *Manager) kickCopies() {
	select {
	case m.copyKick <- struct{}{}:
	default:
	}
}

func (m *Manager) copyLoop(ctx context.Context) {
	t := time.NewTicker(copyEvery)
	defer t.Stop()
	for {
		m.copyRound(ctx)
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		case <-m.copyKick:
		}
	}
}

// copyRound looks at the disk and copies what is not on it yet.
func (m *Manager) copyRound(ctx context.Context) {
	m.copyMu.Lock()
	defer m.copyMu.Unlock()
	ready, err := m.lookAtDisk(ctx)
	if err != nil {
		m.copyProblem(ctx, CopyBroken, err.Error())
		return
	}
	on, err := m.d.Store.GetSetting(ctx, settingCopies)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		m.d.Log.Error("read backup copy setting", "err", err)
		return
	}
	if on == "" && ready {
		// Preparing a disk is asking for copies.
		on = "on"
		if err := m.d.Store.SetSetting(ctx, settingCopies, on); err != nil {
			m.d.Log.Error("turn on backup copies", "err", err)
			return
		}
	}
	m.mu.Lock()
	if on != "on" || ready {
		m.copies.missing = time.Time{}
	} else if m.copies.missing.IsZero() {
		m.copies.missing = time.Now()
	}
	missing := m.copies.missing
	m.mu.Unlock()
	if on != "on" {
		m.setCopyProblem("", "")
		return
	}
	if !ready {
		if time.Since(missing) >= m.copyPatience {
			m.copyProblem(ctx, CopyMissing, "")
		}
		return
	}
	problem, detail := m.copyAll(ctx)
	if ctx.Err() != nil {
		return
	}
	m.copyProblem(ctx, problem, detail)
}

// lookAtDisk refreshes what is known about the disk.
func (m *Manager) lookAtDisk(ctx context.Context) (ready bool, err error) {
	d, err := m.d.Agent.GetCopyDisk(ctx, connect.NewRequest(&agentv1.GetCopyDiskRequest{}))
	if err != nil {
		return false, err
	}
	m.mu.Lock()
	m.copies.disk = d.Msg
	m.mu.Unlock()
	switch d.Msg.GetState() {
	case agentv1.CopyDiskState_COPY_DISK_STATE_READY:
	case agentv1.CopyDiskState_COPY_DISK_STATE_FAILED:
		return false, errors.New(d.Msg.GetError())
	default:
		m.mu.Lock()
		m.copies.copies = nil
		m.mu.Unlock()
		return false, nil
	}
	res, err := m.d.Agent.ListCopies(ctx, connect.NewRequest(&agentv1.ListCopiesRequest{}))
	if err != nil {
		return false, err
	}
	list := make([]diskCopy, 0, len(res.Msg.GetCopies()))
	for _, c := range res.Msg.GetCopies() {
		if dc, ok := parseCopy(c); ok {
			list = append(list, dc)
		}
	}
	slices.SortStableFunc(list, func(a, b diskCopy) int { return b.CreatedAt.Compare(a.CreatedAt) })
	m.mu.Lock()
	m.copies.copies = list
	m.mu.Unlock()
	return true, nil
}

var sha256Pattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// parseCopy reads a copy's note. The disk may come from anywhere, so a note
// is taken only when it makes sense.
func parseCopy(c *agentv1.BackupCopy) (diskCopy, bool) {
	var n copyInfo
	if json.Unmarshal(c.GetInfo(), &n) != nil || n.Version < 1 || !sha256Pattern.MatchString(n.Backup.SHA256) ||
		uint64(n.Backup.Size) != c.GetSize() { //nolint:gosec // compared, not used
		return diskCopy{}, false
	}
	switch n.Backup.Kind {
	case store.BackupManual, store.BackupScheduled, store.BackupPreUpdate, store.BackupPreRestore:
	default:
		return diskCopy{}, false
	}
	name, err := validName(n.Server.Name)
	if err != nil {
		return diskCopy{}, false
	}
	n.Server.Name = name
	b := n.Backup
	return diskCopy{server: n.Server, Backup: store.Backup{
		ID: c.GetBackupId(), InstanceID: c.GetInstanceId(), Kind: b.Kind, Status: store.BackupOK, Note: b.Note, Files: b.Files,
		Bytes: b.Bytes, Size: b.Size, SHA256: b.SHA256, Pinned: b.Pinned, CreatedBy: b.CreatedBy, CreatedAt: b.CreatedAt,
	}}, true
}

func newCopyInfo(in store.Instance, b store.Backup) ([]byte, error) {
	n := copyInfo{
		Version: copyInfoVersion,
		Server: copyServer{
			Name: in.Name, Template: in.TemplateID, Settings: in.Settings, Install: in.Install, Ports: map[string]int{},
			BackupKeepLast: in.BackupKeepLast, BackupKeepDaily: in.BackupKeepDaily,
		},
		Backup: copyBackup{
			Kind: b.Kind, Note: b.Note, Files: b.Files, Bytes: b.Bytes, Size: b.Size, SHA256: b.SHA256, Pinned: b.Pinned,
			CreatedBy: b.CreatedBy, CreatedAt: b.CreatedAt,
		},
	}
	for _, p := range in.Ports {
		n.Server.Ports[p.Name] = p.Port
		if p.Public {
			n.Server.Public = append(n.Server.Public, p.Name)
		}
	}
	return json.Marshal(n)
}

// copyAll brings the disk up to date and returns the worst problem.
func (m *Manager) copyAll(ctx context.Context) (problem, detail string) {
	rules := m.copyRules(ctx)
	list, err := m.d.Store.Instances(ctx)
	if err != nil {
		return CopyFailed, err.Error()
	}
	type job struct {
		in store.Instance
		b  store.Backup
	}
	var jobs []job
	for _, in := range list {
		local, err := m.d.Store.Backups(ctx, in.ID)
		if err != nil {
			return CopyFailed, err.Error()
		}
		add, drop := planCopies(local, m.copiesOf(in.ID), rules)
		for _, b := range drop {
			if err := m.deleteCopy(ctx, b); err != nil {
				return CopyBroken, err.Error()
			}
		}
		for _, b := range add {
			jobs = append(jobs, job{in, b})
		}
	}
	// Newest first: when the disk has little time or room, the newest
	// backups matter most.
	slices.SortStableFunc(jobs, func(a, b job) int { return b.b.CreatedAt.Compare(a.b.CreatedAt) })
	defer func() {
		m.mu.Lock()
		m.copies.copying, m.copies.waiting = "", 0
		m.mu.Unlock()
	}()
	for i, j := range jobs {
		if ctx.Err() != nil {
			return "", ""
		}
		m.mu.Lock()
		at, failedBefore := m.copies.failed[j.b.ID]
		m.copies.copying, m.copies.waiting = j.in.Name, len(jobs)-i
		m.mu.Unlock()
		if failedBefore && time.Since(at) < copyRetry {
			problem, detail = CopyFailed, m.copyDetail()
			continue
		}
		d, err := m.d.Agent.GetCopyDisk(ctx, connect.NewRequest(&agentv1.GetCopyDiskRequest{}))
		if err != nil || d.Msg.GetState() != agentv1.CopyDiskState_COPY_DISK_STATE_READY {
			return "", "" // the next round says what is wrong
		}
		// Leave a little room, also for the notes.
		if need := uint64(j.b.Size) + 64<<20; d.Msg.GetFreeBytes() < need { //nolint:gosec // non-negative
			return CopyFull, ""
		}
		err = m.copyOne(ctx, j.in, j.b)
		if ctx.Err() != nil {
			return "", ""
		}
		m.mu.Lock()
		if err == nil {
			delete(m.copies.failed, j.b.ID)
		} else {
			m.copies.failed[j.b.ID] = time.Now()
		}
		m.mu.Unlock()
		if err != nil {
			// Its own rule may have removed the backup in the meantime.
			if _, gone := m.d.Store.Backup(ctx, j.in.ID, j.b.ID); errors.Is(gone, store.ErrNotFound) {
				continue
			}
			m.d.Log.Warn("copy backup", "instance", j.in.ID, "backup", j.b.ID, "err", err)
			problem, detail = CopyFailed, err.Error()
		}
	}
	return problem, detail
}

func (m *Manager) copyDetail() string {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.copies.detail
}

func (m *Manager) copyOne(ctx context.Context, in store.Instance, b store.Backup) error {
	info, err := newCopyInfo(in, b)
	if err != nil {
		return err
	}
	start := time.Now()
	if _, err := m.d.Agent.CopyBackup(ctx, connect.NewRequest(&agentv1.CopyBackupRequest{
		InstanceId: in.ID, BackupId: b.ID, Sha256: b.SHA256, Info: info,
	})); err != nil {
		return agentText(err)
	}
	m.d.Log.Info("backup copied to the backup disk", "instance", in.ID, "backup", b.ID, "size", b.Size, "took", time.Since(start).Round(time.Millisecond))
	if d, err := m.d.Agent.GetCopyDisk(ctx, connect.NewRequest(&agentv1.GetCopyDiskRequest{})); err == nil {
		m.mu.Lock()
		m.copies.disk = d.Msg
		m.mu.Unlock()
	}
	dc, ok := parseCopy(&agentv1.BackupCopy{InstanceId: in.ID, BackupId: b.ID, Size: uint64(b.Size), Info: info}) //nolint:gosec // non-negative
	if ok {
		m.mu.Lock()
		m.copies.copies = append(slices.Clone(m.copies.copies), dc)
		slices.SortStableFunc(m.copies.copies, func(a, b diskCopy) int { return b.CreatedAt.Compare(a.CreatedAt) })
		m.mu.Unlock()
	}
	return nil
}

// agentText takes the RPC code off an error, which people do not need.
func agentText(err error) error {
	var ce *connect.Error
	if errors.As(err, &ce) {
		return errors.New(ce.Message())
	}
	return err
}

// planCopies compares a server's backups with their copies. The rule looks
// at both together, so nothing is copied that would be removed right away.
// Pinned backups stay, and so do copies whose backup was deleted by hand.
func planCopies(local []store.Backup, onDisk []store.Backup, r CopyRules) (add, drop []store.Backup) {
	have := map[string]bool{}
	var all []store.Backup
	for _, b := range local {
		if b.Status == store.BackupOK {
			all = append(all, b)
			have[b.ID] = true
		}
	}
	disk := map[string]bool{}
	for _, b := range onDisk {
		disk[b.ID] = true
		if !have[b.ID] {
			all = append(all, b)
		}
	}
	slices.SortStableFunc(all, func(a, b store.Backup) int { return b.CreatedAt.Compare(a.CreatedAt) })
	expired := map[string]bool{}
	for _, b := range store.ExpiredBackups(all, r.KeepLast, r.KeepDaily, time.Local) {
		expired[b.ID] = true
		if disk[b.ID] {
			drop = append(drop, b)
		}
	}
	for _, b := range all {
		if !disk[b.ID] && !expired[b.ID] {
			add = append(add, b)
		}
	}
	return add, drop
}

func (m *Manager) deleteCopy(ctx context.Context, b store.Backup) error {
	if _, err := m.d.Agent.DeleteCopy(ctx, connect.NewRequest(&agentv1.DeleteCopyRequest{InstanceId: b.InstanceID, BackupId: b.ID})); err != nil {
		return agentText(err)
	}
	m.mu.Lock()
	m.copies.copies = slices.DeleteFunc(slices.Clone(m.copies.copies), func(c diskCopy) bool { return c.InstanceID == b.InstanceID && c.ID == b.ID })
	m.mu.Unlock()
	return nil
}

func (m *Manager) setCopyProblem(problem, detail string) {
	m.mu.Lock()
	m.copies.problem, m.copies.detail = problem, detail
	m.mu.Unlock()
}

// copyProblem remembers how the last round went. A problem is written to
// the activity log once, not at every round, and so is its end.
func (m *Manager) copyProblem(ctx context.Context, problem, detail string) {
	m.setCopyProblem(problem, detail)
	told, err := m.d.Store.GetSetting(ctx, settingCopiesTold)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return
	}
	if told == problem {
		return
	}
	if err := m.d.Store.SetSetting(ctx, settingCopiesTold, problem); err != nil {
		m.d.Log.Error("remember backup copy problem", "err", err)
		return
	}
	e := store.AuditEntry{Username: "system", Action: auditCopyWorksAgain}
	if problem != "" {
		e.Action, e.Details = auditCopyProblem, map[string]any{"problem": problem, "error": detail}
		m.d.Log.Warn("backup copies have a problem", "problem", problem, "err", detail)
	}
	if err := m.d.Store.Audit(ctx, e); err != nil {
		m.d.Log.Error("audit write failed", "action", e.Action, "err", err)
	}
}

func (m *Manager) copyRules(ctx context.Context) CopyRules {
	v, err := m.d.Store.GetSetting(ctx, settingCopiesKeep)
	r := DefaultCopyRules
	if err != nil || json.Unmarshal([]byte(v), &r) != nil {
		return DefaultCopyRules
	}
	return r
}

// SetCopies turns copying on or off and sets how much is kept.
func (m *Manager) SetCopies(ctx context.Context, on bool, r CopyRules) error {
	if r.KeepLast < 1 || r.KeepLast > MaxKeepLast || r.KeepDaily < 0 || r.KeepDaily > MaxKeepDaily {
		return say.Errorf("%w: keep 1 to %d recent backups and 0 to %d daily ones", ErrInvalid, MaxKeepLast, MaxKeepDaily)
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	if err := m.d.Store.SetSetting(ctx, settingCopiesKeep, string(b)); err != nil {
		return err
	}
	v := "off"
	if on {
		v = "on"
	}
	if err := m.d.Store.SetSetting(ctx, settingCopies, v); err != nil {
		return err
	}
	m.kickCopies()
	return nil
}

// CheckCopyDisk looks at the disk now, unless a copy is being made.
func (m *Manager) CheckCopyDisk(ctx context.Context) {
	if m.copyMu.TryLock() {
		_, _ = m.lookAtDisk(ctx)
		m.copyMu.Unlock()
	}
	m.mu.Lock()
	clear(m.copies.failed) // try everything again
	m.mu.Unlock()
	m.kickCopies()
}

// CopyStatus returns the state of the backup disk.
func (m *Manager) CopyStatus(ctx context.Context) (CopyStatus, error) {
	on, err := m.d.Store.GetSetting(ctx, settingCopies)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return CopyStatus{}, err
	}
	list, err := m.d.Store.Instances(ctx)
	if err != nil {
		return CopyStatus{}, err
	}
	names := map[string]string{}
	for _, in := range list {
		names[in.ID] = in.Name
	}
	m.mu.Lock()
	c := m.copies
	m.mu.Unlock()
	st := CopyStatus{
		Enabled: on == "on", State: "absent", Rules: m.copyRules(ctx), Problem: c.problem, Detail: c.detail,
		Copying: c.copying, Waiting: c.waiting, Total: c.disk.GetTotalBytes(), Free: c.disk.GetFreeBytes(),
	}
	switch c.disk.GetState() {
	case agentv1.CopyDiskState_COPY_DISK_STATE_READY:
		st.State = "ready"
	case agentv1.CopyDiskState_COPY_DISK_STATE_FAILED:
		st.State = "failed"
	}
	at := map[string]int{}
	for _, b := range c.copies { // newest first
		i, ok := at[b.InstanceID]
		if !ok {
			i = len(st.Servers)
			at[b.InstanceID] = i
			name, known := names[b.InstanceID]
			st.Servers = append(st.Servers, CopiedServer{
				ID: b.InstanceID, Name: cmp.Or(name, b.server.Name), Template: b.server.Template, Known: known, Newest: b.CreatedAt,
			})
		}
		st.Servers[i].Copies++
		st.Servers[i].Size += b.Size
	}
	return st, nil
}

func (m *Manager) copiesOf(id string) []store.Backup {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []store.Backup
	for _, c := range m.copies.copies {
		if c.InstanceID == id {
			out = append(out, c.Backup)
		}
	}
	return out
}

// Copies lists a server's backups on the backup disk, newest first.
func (m *Manager) Copies(ctx context.Context, id string) ([]store.Backup, error) {
	if _, err := m.Get(ctx, id); err != nil {
		return nil, err
	}
	return m.copiesOf(id), nil
}

// GetCopy returns one copy.
func (m *Manager) GetCopy(id, backupID string) (store.Backup, error) {
	for _, b := range m.copiesOf(id) {
		if b.ID == backupID {
			return b, nil
		}
	}
	return store.Backup{}, ErrBackupNotFound
}

// DeleteCopy removes a copy whose backup the panel no longer has. The
// others would only be copied again.
func (m *Manager) DeleteCopy(ctx context.Context, id, backupID string) error {
	b, err := m.GetCopy(id, backupID)
	if err != nil {
		return err
	}
	if _, err := m.d.Store.Backup(ctx, id, backupID); err == nil {
		return say.Errorf("%w: this backup is still on the panel's own disk; delete it there first", ErrState)
	} else if !errors.Is(err, store.ErrNotFound) {
		return err
	}
	if err := m.deleteCopy(ctx, b); err != nil {
		return fmt.Errorf("%w: %w", ErrAgent, err)
	}
	return nil
}

// DeleteCopiedServer removes all copies of a server the panel does not have.
func (m *Manager) DeleteCopiedServer(ctx context.Context, id string) error {
	if _, err := m.Get(ctx, id); err == nil {
		return say.Errorf("%w: this server still exists; its copies follow the rule for the disk", ErrState)
	} else if !errors.Is(err, ErrNotFound) {
		return err
	}
	list := m.copiesOf(id)
	if len(list) == 0 {
		return ErrBackupNotFound
	}
	for _, b := range list {
		if err := m.deleteCopy(ctx, b); err != nil {
			return fmt.Errorf("%w: %w", ErrAgent, err)
		}
	}
	return nil
}

// ---- bringing a server back ----

// copyRef is a copy that a new server starts from. It is stored until the
// files are in place, so that trying a failed install again never makes an
// empty server.
type copyRef struct {
	BackupID string    `json:"backup"`
	SHA256   string    `json:"sha256"`
	At       time.Time `json:"at"`
	// Install is what was installed when the backup was made.
	Install map[string]string `json:"install"`
}

// BringBack makes a server again from its newest copy on the backup disk,
// or from the given one. It gets the ID it had, so that its other copies
// belong to it again.
func (m *Manager) BringBack(ctx context.Context, id, backupID string, acceptEULA bool, by string) (store.Instance, error) {
	if _, err := m.Get(ctx, id); err == nil {
		return store.Instance{}, say.Errorf("%w: this server still exists; restore the backup from its Backups page", ErrState)
	} else if !errors.Is(err, ErrNotFound) {
		return store.Instance{}, err
	}
	m.mu.Lock()
	i := slices.IndexFunc(m.copies.copies, func(c diskCopy) bool {
		return c.InstanceID == id && (backupID == "" || c.ID == backupID)
	})
	var c diskCopy
	if i >= 0 {
		c = m.copies.copies[i]
	}
	m.mu.Unlock()
	if i < 0 {
		return store.Instance{}, ErrBackupNotFound
	}
	t, ok := m.d.Templates.Get(c.server.Template)
	if !ok {
		return store.Instance{}, say.Errorf("%w: this panel does not know the game %s. Add it under More games first", ErrUnknownTemplate, c.server.Template)
	}
	// Settings this version of the panel does not know or accept are left
	// out; the game's own files have the real values anyway.
	settings := map[string]any{}
	for k, v := range c.server.Settings {
		if _, err := t.Apply(nil, map[string]any{k: v}); err == nil {
			settings[k] = v
		}
	}
	ci := CreateInput{
		Name: c.server.Name, TemplateID: t.ID, Settings: settings, AcceptEULA: acceptEULA, By: by,
		back: &bringBack{id: id, server: c.server, ref: copyRef{BackupID: c.ID, SHA256: c.SHA256, At: c.CreatedAt, Install: c.server.Install}},
	}
	in, err := m.Create(ctx, ci)
	if errors.Is(err, ErrPortConflict) {
		// Something else has the old ports by now.
		ci.back.server.Ports = nil
		in, err = m.Create(ctx, ci)
	}
	return in, err
}

type bringBack struct {
	id     string
	server copyServer
	ref    copyRef
}

// template returns the server's game with the optional ports it had.
func (b *bringBack) template(t *templates.Template) *templates.Template {
	c := *t
	c.Ports = slices.Clone(t.Ports)
	for i := range c.Ports {
		if _, had := b.server.Ports[c.Ports[i].Name]; had {
			c.Ports[i].Optional = false
		}
	}
	return &c
}

// ports returns the ports to ask for: the old ones, where the game still
// has them.
func (b *bringBack) ports(t *templates.Template) map[string]int {
	out := map[string]int{}
	for _, p := range t.Ports {
		if n := b.server.Ports[p.Name]; n >= 1024 && n <= 65535 {
			out[p.Name] = n
		}
	}
	return out
}

func (m *Manager) pendingBack(ctx context.Context, id string) (*copyRef, error) {
	v, err := m.d.Store.GetSetting(ctx, settingBringBack+id)
	if errors.Is(err, store.ErrNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r copyRef
	if err := json.Unmarshal([]byte(v), &r); err != nil {
		return nil, err
	}
	return &r, nil
}

// unpackCopy puts the files of a copy into a new server.
func (m *Manager) unpackCopy(ctx context.Context, id string, r *copyRef) error {
	m.panel(ctx, id, "Bringing back the backup of "+r.At.Local().Format("2 Jan 2006 15:04")+" from the backup disk…")
	res, err := m.d.Agent.RestoreBackup(ctx, connect.NewRequest(&agentv1.RestoreBackupRequest{
		InstanceId: id, BackupId: r.BackupID, FromCopy: true, Sha256: r.SHA256,
	}))
	if err != nil {
		return say.Errorf("the files could not be brought back from the backup disk: %s", agentText(err))
	}
	m.panel(ctx, id, fmt.Sprintf("Restored %d files (%s).", res.Msg.GetFiles(), humanBytes(res.Msg.GetBytes())))
	return nil
}
