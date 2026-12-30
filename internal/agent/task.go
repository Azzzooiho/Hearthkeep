// SPDX-License-Identifier: AGPL-3.0-or-later

package agent

import (
	"context"
	"crypto/rand"
	"crypto/sha1" //nolint:gosec // Mojang publishes SHA-1 checksums; we only compare them
	"crypto/sha256"
	"crypto/sha512"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/moby/moby/api/pkg/stdcopy"
	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"

	"github.com/azzzooiho/hearthkeep/internal/agent/console"
	"github.com/azzzooiho/hearthkeep/internal/agent/dockerx"
	"github.com/azzzooiho/hearthkeep/internal/agent/files"
	agentv1 "github.com/azzzooiho/hearthkeep/internal/gen/hearthkeep/agent/v1"
	"github.com/azzzooiho/hearthkeep/internal/version"
)

// TaskSpec is a one-off command run against an instance's data.
type TaskSpec struct {
	InstanceID string
	Image      string
	Command    []string
	Env        []string
	Workdir    string
	Memory     int64
	Timeout    time.Duration
	// SteamProfile mounts the agent's folder for one Steam login at /steam
	// and points HOME there, so SteamCMD keeps its updates and cached login.
	SteamProfile string
	// Stdin keeps standard input open for SendTaskInput.
	Stdin bool
	// Redact lists text to hide from the output.
	Redact []string
}

// steamProfileRe limits Steam profile names to safe folder names.
var steamProfileRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

// steamMount is where a Steam profile is mounted in a task.
const steamMount = "/steam"

// taskIO is the input side of a running task.
type taskIO struct {
	mu     sync.Mutex
	conn   io.Writer
	redact []string
}

func (t *taskIO) hide(s string) string {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, r := range t.redact {
		if r != "" {
			s = strings.ReplaceAll(s, r, "********")
		}
	}
	return s
}

func (t *taskIO) addRedact(r []string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, x := range r {
		if x != "" {
			t.redact = append(t.redact, x)
		}
	}
}

// ErrNoTask is returned when an instance has no task waiting for input.
var ErrNoTask = errors.New("no task is waiting for input")

// SendTaskInput writes a line to the instance's running task.
func (rt *Runtime) SendTaskInput(id, data string, redact []string) error {
	if strings.ContainsAny(data, "\r\n") {
		return errors.New("input must be a single line")
	}
	rt.mu.Lock()
	t := rt.tasks[id]
	rt.mu.Unlock()
	if t == nil {
		return ErrNoTask
	}
	t.addRedact(redact)
	t.mu.Lock()
	defer t.mu.Unlock()
	_, err := io.WriteString(t.conn, data+"\n")
	return err
}

// steamProfileDir returns (and creates) a Steam profile's folder.
func (rt *Runtime) steamProfileDir(profile string) (string, error) {
	if rt.steamDir == "" {
		return "", errors.New("Steam profiles are not available on this node")
	}
	if !steamProfileRe.MatchString(profile) {
		return "", fmt.Errorf("invalid Steam profile name %q", profile)
	}
	dir := filepath.Join(rt.steamDir, profile)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	return dir, nil
}

// RemoveSteamProfile deletes a Steam profile's folder.
func (rt *Runtime) RemoveSteamProfile(profile string) error {
	if rt.steamDir == "" || !steamProfileRe.MatchString(profile) {
		return fmt.Errorf("invalid Steam profile name %q", profile)
	}
	return os.RemoveAll(filepath.Join(rt.steamDir, profile))
}

// RunTask runs a task container to completion, sending output lines to
// out. It returns the exit code.
func (rt *Runtime) RunTask(ctx context.Context, t TaskSpec, out func([]console.Line)) (int, error) {
	dataDir, err := rt.Prepare(t.InstanceID)
	if err != nil {
		return 0, err
	}
	if rt.isRoot {
		return 0, ErrRunAsRoot
	}
	if t.Timeout <= 0 {
		t.Timeout = 30 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, t.Timeout)
	defer cancel()
	if err := rt.ensureImage(ctx, t.Image); err != nil {
		return 0, err
	}
	if err := rt.ensureNetwork(ctx, t.InstanceID); err != nil {
		return 0, err
	}
	workdir := t.Workdir
	if workdir == "" {
		workdir = dataMount
	}
	name := fmt.Sprintf("%s-task-%s", containerName(t.InstanceID), rand.Text()[:8])
	data, err := rt.bind(ctx, dataDir, dataMount)
	if err != nil {
		return 0, err
	}
	hc := rt.hardenedHost(t.InstanceID, data, t.Memory, 0, 0)
	home := dataMount
	if t.SteamProfile != "" {
		sdir, err := rt.steamProfileDir(t.SteamProfile)
		if err != nil {
			return 0, err
		}
		m, err := rt.bind(ctx, sdir, steamMount)
		if err != nil {
			return 0, err
		}
		hc.Mounts = append(hc.Mounts, m)
		hc.SecurityOpt = append(hc.SecurityOpt, "seccomp="+steamcmdSeccomp)
		home = steamMount
	}
	cfg := &container.Config{
		Image:        t.Image,
		Cmd:          t.Command,
		Env:          append([]string{"HOME=" + home}, t.Env...),
		WorkingDir:   workdir,
		User:         rt.runAs,
		AttachStdout: true,
		AttachStderr: true,
		AttachStdin:  t.Stdin,
		OpenStdin:    t.Stdin,
		Labels:       labels(t.InstanceID, map[string]string{LabelTask: "true", dockerx.LabelNode: rt.nodeID}),
	}
	created, err := rt.api.ContainerCreate(ctx, client.ContainerCreateOptions{Name: strings.ToLower(name), Config: cfg, HostConfig: hc})
	if err != nil {
		return 0, fmt.Errorf("create task container: %w", err)
	}
	defer func() {
		rctx, rcancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer rcancel()
		_, _ = rt.api.ContainerRemove(rctx, created.ID, client.ContainerRemoveOptions{Force: true})
	}()
	att, err := rt.api.ContainerAttach(ctx, created.ID, client.ContainerAttachOptions{Stream: true, Stdout: true, Stderr: true, Stdin: t.Stdin})
	if err != nil {
		return 0, fmt.Errorf("attach task: %w", err)
	}
	defer att.Close()
	tio := &taskIO{conn: att.Conn}
	tio.addRedact(t.Redact)
	if t.Stdin {
		rt.mu.Lock()
		if rt.tasks[t.InstanceID] != nil {
			rt.mu.Unlock()
			return 0, errors.New("another task with input is running for this server")
		}
		rt.tasks[t.InstanceID] = tio
		rt.mu.Unlock()
		defer func() {
			rt.mu.Lock()
			delete(rt.tasks, t.InstanceID)
			rt.mu.Unlock()
		}()
	}
	buf := console.NewBuffer(200)
	_, live, unsub := buf.Subscribe(0)
	defer unsub()
	copied := make(chan struct{})
	go func() {
		defer close(copied)
		o, e := console.NewWriter(buf, console.Stdout), console.NewWriter(buf, console.Stderr)
		for _, w := range []*console.Writer{o, e} {
			w.SetFilter(tio.hide)
			if t.Stdin {
				w.FlushWhenIdle(500 * time.Millisecond)
			}
		}
		_, _ = stdcopy.StdCopy(o, e, att.Reader)
		o.Flush()
		e.Flush()
	}()
	if _, err := rt.api.ContainerStart(ctx, created.ID, client.ContainerStartOptions{}); err != nil {
		return 0, fmt.Errorf("start task: %w", err)
	}
	wait := rt.api.ContainerWait(ctx, created.ID, client.ContainerWaitOptions{Condition: container.WaitConditionNotRunning})
	for {
		select {
		case ls := <-live:
			out(ls)
		case res := <-wait.Result:
			<-copied
			for drained := false; !drained; {
				select {
				case ls := <-live:
					out(ls)
				default:
					drained = true
				}
			}
			return int(res.StatusCode), nil
		case err := <-wait.Error:
			return 0, err
		case <-ctx.Done():
			return 0, fmt.Errorf("task did not finish within %s", t.Timeout)
		}
	}
}

// Checksums are the expected hex digests of a download; empty ones are
// not checked.
type Checksums struct {
	SHA1, SHA256, SHA512 string
}

// httpClient downloads game files. It honours HTTPS_PROXY.
var httpClient = &http.Client{
	Transport: &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 15 * time.Second}).DialContext,
		TLSHandshakeTimeout:   15 * time.Second,
		ResponseHeaderTimeout: 60 * time.Second,
	},
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 10 {
			return errors.New("too many redirects")
		}
		if via[0].URL.Scheme == "https" && req.URL.Scheme != "https" {
			return errors.New("the download was redirected to an insecure address")
		}
		return nil
	},
}

// maxDownload bounds a single download.
const maxDownload = 8 << 30

// Download fetches a URL into an instance's data directory, verifying the
// checksum when one is given. progress is called at most four times a
// second.
func (rt *Runtime) Download(ctx context.Context, id, url, dest string, sums Checksums, progress func(done, total uint64)) error {
	if !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "http://") {
		return errors.New("only http and https downloads are supported")
	}
	dataDir, err := rt.Prepare(id)
	if err != nil {
		return err
	}
	d, err := files.Open(dataDir)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", version.UserAgent())
	resp, err := httpClient.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download %s: HTTP %s", url, resp.Status)
	}
	f, commit, abort, err := d.Create(dest)
	if err != nil {
		return err
	}
	defer abort()
	type check struct {
		name, want string
		h          hash.Hash
	}
	var checks []check
	if sums.SHA1 != "" {
		checks = append(checks, check{"SHA-1", sums.SHA1, sha1.New()}) //nolint:gosec // checksum comparison only
	}
	if sums.SHA256 != "" {
		checks = append(checks, check{"SHA-256", sums.SHA256, sha256.New()})
	}
	if sums.SHA512 != "" {
		checks = append(checks, check{"SHA-512", sums.SHA512, sha512.New()})
	}
	w := d.Room().Writer(f)
	for _, c := range checks {
		w = io.MultiWriter(w, c.h)
	}
	total := uint64(max(resp.ContentLength, 0)) //nolint:gosec // non-negative
	var done uint64
	last := time.Time{}
	body := io.LimitReader(resp.Body, maxDownload+1)
	buf := make([]byte, 256*1024)
	for {
		n, rerr := body.Read(buf)
		if n > 0 {
			if _, err := w.Write(buf[:n]); err != nil {
				return err
			}
			done += uint64(n) //nolint:gosec // n is positive
			if done > maxDownload {
				return errors.New("download is larger than 8 GiB")
			}
			if progress != nil && time.Since(last) > 250*time.Millisecond {
				last = time.Now()
				progress(done, total)
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return rerr
		}
	}
	for _, c := range checks {
		if !strings.EqualFold(hex.EncodeToString(c.h.Sum(nil)), c.want) {
			return fmt.Errorf("download %s: %s checksum mismatch", url, c.name)
		}
	}
	if progress != nil {
		progress(done, total)
	}
	return commit()
}

// PortsInUse reports which of the given ports cannot be bound on the node.
func PortsInUse(ports []*agentv1.PortBinding) []*agentv1.PortBinding {
	var out []*agentv1.PortBinding
	for _, p := range ports {
		if p.GetHostPort() == 0 {
			continue
		}
		addr := fmt.Sprintf(":%d", p.GetHostPort())
		var err error
		if p.GetProtocol() == agentv1.Protocol_PROTOCOL_UDP {
			var c net.PacketConn
			c, err = net.ListenPacket("udp", addr) //nolint:noctx // immediate close, no I/O
			if err == nil {
				_ = c.Close()
			}
		} else {
			var l net.Listener
			l, err = net.Listen("tcp", addr) //nolint:noctx // immediate close, no I/O
			if err == nil {
				_ = l.Close()
			}
		}
		if err != nil {
			out = append(out, p)
		}
	}
	return out
}

// CopyData copies one instance's data directory into another's.
func (rt *Runtime) CopyData(src, dst string) (files.Stats, error) {
	sdir, err := rt.DataDir(src)
	if err != nil {
		return files.Stats{}, err
	}
	ddir, err := rt.Prepare(dst)
	if err != nil {
		return files.Stats{}, err
	}
	s, err := files.Open(sdir)
	if err != nil {
		return files.Stats{}, err
	}
	defer func() { _ = s.Close() }()
	if ents, _ := os.ReadDir(ddir); len(ents) > 0 {
		return files.Stats{}, errors.New("target instance folder is not empty")
	}
	d, err := files.Open(ddir)
	if err != nil {
		return files.Stats{}, err
	}
	defer func() { _ = d.Close() }()
	return s.CopyTo(d)
}
