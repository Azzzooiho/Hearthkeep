// SPDX-License-Identifier: AGPL-3.0-or-later

// Package sftpd is the built-in SFTP server. People sign in with their panel
// username and password and see one folder per game server they may open
// files on; each folder is the server's data directory, opened with os.Root
// so nothing outside it can be reached, symbolic links included.
//
// Only the "sftp" subsystem is offered: no shell, no commands, no port
// forwarding.
package sftpd

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"net"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/azzzooiho/hearthkeep/internal/agent/files"

	"github.com/pkg/sftp"
	"golang.org/x/crypto/ssh"
)

// Folder is a game server a user can reach over SFTP.
type Folder struct {
	// Name is the folder's name at the top level.
	Name       string
	InstanceID string
	// Write allows changes; without it the folder is read-only.
	Write bool
}

// Auth is what the SFTP server asks the panel.
type Auth interface {
	// Login checks a username and password and returns the user's ID.
	// needCode says the account uses two-step login, so SecondFactor
	// must pass too.
	Login(ctx context.Context, username, password, ip string) (userID int64, needCode bool, err error)
	// SecondFactor checks a two-step code (or a recovery code).
	SecondFactor(ctx context.Context, userID int64, username, code, ip string) error
	// Folders lists the servers the user may reach now. It fails when the
	// user was disabled or deleted, which ends their access at once.
	Folders(ctx context.Context, userID int64) ([]Folder, error)
}

// Options configure the server.
type Options struct {
	// HostKeyFile holds the server's ed25519 key; it is created if missing.
	HostKeyFile string
	// DataDir returns an instance's data directory.
	DataDir func(instanceID string) (string, error)
	Auth    Auth
	Log     *slog.Logger
	// MaxConns bounds open connections (default 64).
	MaxConns int
	// IdleTimeout closes a connection with no traffic (default 15 minutes).
	IdleTimeout time.Duration
}

// Server is an SFTP server.
type Server struct {
	o      Options
	config *ssh.ServerConfig
	signer ssh.Signer
	sem    chan struct{}
}

// handshakeTimeout bounds the SSH handshake and sign-in.
const handshakeTimeout = 30 * time.Second

// folderCacheTTL is how long a connection keeps a user's folder list.
const folderCacheTTL = 5 * time.Second

// New loads or creates the host key and returns a server.
func New(o Options) (*Server, error) {
	if o.Log == nil {
		o.Log = slog.Default()
	}
	if o.MaxConns <= 0 {
		o.MaxConns = 64
	}
	if o.IdleTimeout <= 0 {
		o.IdleTimeout = 15 * time.Minute
	}
	signer, err := loadHostKey(o.HostKeyFile)
	if err != nil {
		return nil, err
	}
	s := &Server{o: o, signer: signer, sem: make(chan struct{}, o.MaxConns)}
	s.config = &ssh.ServerConfig{
		MaxAuthTries:  3,
		ServerVersion: "SSH-2.0-Hearthkeep",
		PasswordCallback: func(meta ssh.ConnMetadata, password []byte) (*ssh.Permissions, error) {
			ip := ""
			if a, ok := meta.RemoteAddr().(*net.TCPAddr); ok {
				ip = a.IP.String()
			}
			ctx, cancel := context.WithTimeout(context.Background(), handshakeTimeout)
			defer cancel()
			uid, needCode, err := o.Auth.Login(ctx, meta.User(), string(password), ip)
			if err != nil {
				return nil, err
			}
			perms := &ssh.Permissions{Extensions: map[string]string{"uid": strconv.FormatInt(uid, 10)}}
			if !needCode {
				return perms, nil
			}
			// The password was right; ask for the two-step code as a
			// second, keyboard-interactive step.
			return nil, &ssh.PartialSuccessError{Next: ssh.ServerAuthCallbacks{
				KeyboardInteractiveCallback: func(meta ssh.ConnMetadata, client ssh.KeyboardInteractiveChallenge) (*ssh.Permissions, error) {
					answers, err := client("", "Hearthkeep two-step login", []string{"Code from your authenticator app: "}, []bool{true})
					if err != nil {
						return nil, err
					}
					if len(answers) != 1 {
						return nil, errors.New("expected one answer")
					}
					ctx, cancel := context.WithTimeout(context.Background(), handshakeTimeout)
					defer cancel()
					if err := o.Auth.SecondFactor(ctx, uid, meta.User(), answers[0], ip); err != nil {
						return nil, err
					}
					return perms, nil
				},
			}}
		},
	}
	s.config.AddHostKey(signer)
	return s, nil
}

// Fingerprint is the host key's SHA-256 fingerprint, which SFTP clients
// show the first time they connect.
func (s *Server) Fingerprint() string { return ssh.FingerprintSHA256(s.signer.PublicKey()) }

func loadHostKey(file string) (ssh.Signer, error) {
	b, err := os.ReadFile(file) //nolint:gosec // path from the panel's configuration
	if errors.Is(err, os.ErrNotExist) {
		_, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			return nil, err
		}
		blk, err := ssh.MarshalPrivateKey(key, "hearthkeep sftp host key")
		if err != nil {
			return nil, err
		}
		b = pem.EncodeToMemory(blk)
		if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
			return nil, err
		}
		if err := os.WriteFile(file, b, 0o600); err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, fmt.Errorf("read SFTP host key: %w", err)
	}
	signer, err := ssh.ParsePrivateKey(b)
	if err != nil {
		return nil, fmt.Errorf("parse SFTP host key %s: %w", file, err)
	}
	return signer, nil
}

// Serve accepts connections on ln until ctx ends.
func (s *Server) Serve(ctx context.Context, ln net.Listener) error {
	go func() {
		<-ctx.Done()
		_ = ln.Close()
	}()
	var wg sync.WaitGroup
	defer wg.Wait()
	for {
		conn, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			var ne net.Error
			if errors.As(err, &ne) && ne.Timeout() {
				time.Sleep(100 * time.Millisecond)
				continue
			}
			return err
		}
		select {
		case s.sem <- struct{}{}:
		default:
			s.o.Log.Warn("too many SFTP connections; refusing one", "remote", conn.RemoteAddr().String())
			_ = conn.Close()
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-s.sem }()
			s.handle(ctx, conn)
		}()
	}
}

// idleConn closes a connection that has been quiet for too long.
type idleConn struct {
	net.Conn
	idle time.Duration
}

func (c *idleConn) Read(b []byte) (int, error) {
	_ = c.SetReadDeadline(time.Now().Add(c.idle))
	return c.Conn.Read(b)
}

func (s *Server) handle(ctx context.Context, raw net.Conn) {
	defer func() { _ = raw.Close() }()
	_ = raw.SetDeadline(time.Now().Add(handshakeTimeout))
	sconn, chans, reqs, err := ssh.NewServerConn(raw, s.config)
	if err != nil {
		s.o.Log.Debug("SFTP handshake failed", "remote", raw.RemoteAddr().String(), "err", err)
		return
	}
	defer func() { _ = sconn.Close() }()
	_ = raw.SetDeadline(time.Time{})
	conn := &idleConn{Conn: raw, idle: s.o.IdleTimeout}
	_ = conn.SetReadDeadline(time.Now().Add(s.o.IdleTimeout))
	uid, _ := strconv.ParseInt(sconn.Permissions.Extensions["uid"], 10, 64)
	log := s.o.Log.With("user", sconn.User(), "remote", raw.RemoteAddr().String())
	log.Info("SFTP session started")
	defer log.Info("SFTP session ended")

	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	go func() {
		<-ctx.Done()
		_ = sconn.Close()
	}()
	// Refuse global requests such as port forwarding.
	go ssh.DiscardRequests(reqs)
	for nc := range chans {
		if nc.ChannelType() != "session" {
			_ = nc.Reject(ssh.UnknownChannelType, "only SFTP is available")
			continue
		}
		ch, chReqs, err := nc.Accept()
		if err != nil {
			continue
		}
		go s.session(ctx, ch, chReqs, &fsys{s: s, uid: uid, ctx: ctx, log: log})
	}
}

func (s *Server) session(ctx context.Context, ch ssh.Channel, reqs <-chan *ssh.Request, fs *fsys) {
	defer func() { _ = ch.Close() }()
	for req := range reqs {
		var sub struct{ Name string }
		if req.Type == "subsystem" && ssh.Unmarshal(req.Payload, &sub) == nil && sub.Name == "sftp" {
			_ = req.Reply(true, nil)
			srv := sftp.NewRequestServer(ch, sftp.Handlers{FileGet: fs, FilePut: fs, FileCmd: fs, FileList: fs})
			go func() {
				<-ctx.Done()
				_ = srv.Close()
			}()
			if err := srv.Serve(); err != nil && !errors.Is(err, io.EOF) {
				fs.log.Debug("SFTP session error", "err", err)
			}
			return
		}
		// No shells, commands or terminals.
		if req.WantReply {
			_ = req.Reply(false, nil)
		}
	}
}

// ---- file system ----

// fsys serves one connection's requests.
type fsys struct {
	s   *Server
	uid int64
	ctx context.Context
	log *slog.Logger

	mu       sync.Mutex
	folders  []Folder
	loadedAt time.Time
}

var errReadOnly = fmt.Errorf("%w: you can only read files on this server", os.ErrPermission)

func (f *fsys) list() ([]Folder, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.folders != nil && time.Since(f.loadedAt) < folderCacheTTL {
		return f.folders, nil
	}
	ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
	defer cancel()
	fs, err := f.s.o.Auth.Folders(ctx, f.uid)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", os.ErrPermission, err)
	}
	f.folders, f.loadedAt = uniqueNames(fs), time.Now()
	return f.folders, nil
}

// uniqueNames makes folder names safe and distinct: a name used twice gets
// the server's ID added.
func uniqueNames(in []Folder) []Folder {
	out := make([]Folder, len(in))
	count := map[string]int{}
	for i, f := range in {
		f.Name = strings.Map(func(r rune) rune {
			if r == '/' || r == '\\' || r < 0x20 || r == 0x7f {
				return '_'
			}
			return r
		}, strings.TrimSpace(f.Name))
		if f.Name == "" || f.Name == "." || f.Name == ".." {
			f.Name = f.InstanceID
		}
		out[i] = f
		count[f.Name]++
	}
	for i := range out {
		if count[out[i].Name] > 1 {
			out[i].Name += " (" + out[i].InstanceID + ")"
		}
	}
	return out
}

// target is a path split into its server folder and the path inside it.
type target struct {
	folder *Folder
	rel    string // "." for the folder itself
}

// resolve finds the folder for an SFTP path. The top level ("/") has no
// folder.
func (f *fsys) resolve(p string) (target, error) {
	p = path.Clean("/" + p)
	if p == "/" {
		return target{}, nil
	}
	first, rest, _ := strings.Cut(strings.TrimPrefix(p, "/"), "/")
	folders, err := f.list()
	if err != nil {
		return target{}, err
	}
	for i := range folders {
		if folders[i].Name == first {
			rel := rest
			if rel == "" {
				rel = "."
			}
			return target{folder: &folders[i], rel: rel}, nil
		}
	}
	return target{}, os.ErrNotExist
}

func (f *fsys) root(t target) (*os.Root, error) {
	dir, err := f.s.o.DataDir(t.folder.InstanceID)
	if err != nil {
		return nil, err
	}
	return os.OpenRoot(dir)
}

// writable resolves a path that a change applies to: inside a folder, not
// the folder itself, with write access.
func (f *fsys) writable(p string) (target, *os.Root, error) {
	t, err := f.resolve(p)
	if err != nil {
		return t, nil, err
	}
	if t.folder == nil || t.rel == "." {
		return t, nil, fmt.Errorf("%w: the server folders themselves can't be changed", os.ErrPermission)
	}
	if !t.folder.Write {
		return t, nil, errReadOnly
	}
	r, err := f.root(t)
	return t, r, err
}

// mapErr turns an os.Root escape into "permission denied" for the client.
func mapErr(err error) error {
	if err == nil || errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission) || errors.Is(err, fs.ErrExist) {
		return err
	}
	if strings.Contains(err.Error(), "escapes") {
		return fmt.Errorf("%w: path leaves the server folder", os.ErrPermission)
	}
	return err
}

// rootFile closes its root along with the file.
type rootFile struct {
	*os.File
	root *os.Root

	mu   sync.Mutex // the server writes several pieces at once
	room *files.Room
}

// WriteAt implements io.WriterAt.
func (r *rootFile) WriteAt(p []byte, off int64) (int, error) {
	r.mu.Lock()
	err := r.room.Take(int64(len(p)))
	r.mu.Unlock()
	if err != nil {
		return 0, err
	}
	return r.File.WriteAt(p, off)
}

func (r *rootFile) Close() error {
	err := r.File.Close()
	_ = r.root.Close()
	return err
}

// Fileread opens a file for reading.
func (f *fsys) Fileread(r *sftp.Request) (io.ReaderAt, error) {
	t, err := f.resolve(r.Filepath)
	if err != nil {
		return nil, err
	}
	if t.folder == nil || t.rel == "." {
		return nil, fmt.Errorf("%w: this is a folder", os.ErrInvalid)
	}
	root, err := f.root(t)
	if err != nil {
		return nil, err
	}
	file, err := files.OpenRegular(root, t.rel, os.O_RDONLY, 0)
	if err != nil {
		_ = root.Close()
		return nil, mapErr(err)
	}
	if st, err := file.Stat(); err != nil || st.IsDir() {
		_ = file.Close()
		_ = root.Close()
		return nil, fmt.Errorf("%w: not a file", os.ErrInvalid)
	}
	return &rootFile{File: file, root: root}, nil
}

// Filewrite opens a file for writing.
func (f *fsys) Filewrite(r *sftp.Request) (io.WriterAt, error) {
	return f.open(r)
}

// OpenFile opens a file for reading and writing.
func (f *fsys) OpenFile(r *sftp.Request) (sftp.WriterAtReaderAt, error) {
	return f.open(r)
}

func (f *fsys) open(r *sftp.Request) (*rootFile, error) {
	t, root, err := f.writable(r.Filepath)
	if err != nil {
		return nil, err
	}
	pf := r.Pflags()
	flags := os.O_WRONLY
	if pf.Read {
		flags = os.O_RDWR
	}
	// O_APPEND is left out: the client sends offsets, and WriteAt refuses
	// files opened for appending.
	if pf.Creat {
		flags |= os.O_CREATE
	}
	if pf.Trunc {
		flags |= os.O_TRUNC
	}
	if pf.Excl {
		flags |= os.O_EXCL
	}
	file, err := files.OpenRegular(root, t.rel, flags, 0o640)
	if err != nil {
		_ = root.Close()
		return nil, mapErr(err)
	}
	return &rootFile{File: file, root: root, room: files.NewRoom(root.Name())}, nil
}

// Filecmd handles changes: rename, delete, make folders, set size or times.
func (f *fsys) Filecmd(r *sftp.Request) error {
	if r.Method == "Rename" {
		return f.rename(r, false)
	}
	t, root, err := f.writable(r.Filepath)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	switch r.Method {
	case "Setstat":
		flags, attrs := r.AttrFlags(), r.Attributes()
		if flags.Size {
			file, err := files.OpenRegular(root, t.rel, os.O_WRONLY, 0)
			if err != nil {
				return mapErr(err)
			}
			err = file.Truncate(int64(attrs.Size)) //nolint:gosec // file sizes fit
			_ = file.Close()
			if err != nil {
				return err
			}
		}
		if flags.Acmodtime {
			if err := root.Chtimes(t.rel, time.Unix(int64(attrs.Atime), 0), time.Unix(int64(attrs.Mtime), 0)); err != nil {
				return mapErr(err)
			}
		}
		// Permission and owner changes are ignored: files belong to the
		// panel and its game containers.
		return nil
	case "Rmdir", "Remove":
		st, err := root.Lstat(t.rel)
		if err != nil {
			return mapErr(err)
		}
		if st.IsDir() != (r.Method == "Rmdir") {
			return fmt.Errorf("%w: use the right command for a file or a folder", os.ErrInvalid)
		}
		return mapErr(root.Remove(t.rel))
	case "Mkdir":
		return mapErr(root.Mkdir(t.rel, 0o750))
	case "Link", "Symlink":
		return sftp.ErrSSHFxOpUnsupported
	}
	return sftp.ErrSSHFxOpUnsupported
}

// PosixRename renames, replacing an existing target.
func (f *fsys) PosixRename(r *sftp.Request) error { return f.rename(r, true) }

func (f *fsys) rename(r *sftp.Request, replace bool) error {
	from, root, err := f.writable(r.Filepath)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	to, err := f.resolve(r.Target)
	if err != nil {
		return err
	}
	if to.folder == nil || to.rel == "." || to.folder.InstanceID != from.folder.InstanceID {
		return fmt.Errorf("%w: files can only be moved within one server's folder", os.ErrPermission)
	}
	if !replace {
		if _, err := root.Lstat(to.rel); err == nil {
			return os.ErrExist
		}
	}
	return mapErr(root.Rename(from.rel, to.rel))
}

// Filelist lists folders and describes files.
func (f *fsys) Filelist(r *sftp.Request) (sftp.ListerAt, error) {
	return f.stat(r, false)
}

// Lstat describes a file without following a symbolic link.
func (f *fsys) Lstat(r *sftp.Request) (sftp.ListerAt, error) {
	return f.stat(r, true)
}

func (f *fsys) stat(r *sftp.Request, lstat bool) (sftp.ListerAt, error) {
	t, err := f.resolve(r.Filepath)
	if err != nil {
		return nil, err
	}
	if t.folder == nil {
		switch r.Method {
		case "List":
			folders, err := f.list()
			if err != nil {
				return nil, err
			}
			out := make(lister, len(folders))
			for i, fo := range folders {
				out[i] = dirInfo(fo.Name, fo.Write)
			}
			sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
			return out, nil
		case "Stat", "Lstat":
			return lister{dirInfo("/", false)}, nil
		}
		return nil, sftp.ErrSSHFxOpUnsupported
	}
	root, err := f.root(t)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	switch r.Method {
	case "List":
		dir, err := files.OpenFolder(root, t.rel)
		if err != nil {
			return nil, mapErr(err)
		}
		defer func() { _ = dir.Close() }()
		entries, err := dir.Readdir(-1)
		if err != nil {
			return nil, err
		}
		sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
		return lister(entries), nil
	case "Stat", "Lstat":
		var st os.FileInfo
		if lstat || r.Method == "Lstat" {
			st, err = root.Lstat(t.rel)
		} else {
			st, err = root.Stat(t.rel)
		}
		if err != nil {
			return nil, mapErr(err)
		}
		if t.rel == "." {
			st = renamed{st, t.folder.Name}
		}
		return lister{st}, nil
	case "Readlink":
		return nil, sftp.ErrSSHFxOpUnsupported
	}
	return nil, sftp.ErrSSHFxOpUnsupported
}

type lister []os.FileInfo

func (l lister) ListAt(out []os.FileInfo, offset int64) (int, error) {
	if offset >= int64(len(l)) {
		return 0, io.EOF
	}
	n := copy(out, l[offset:])
	if n < len(out) {
		return n, io.EOF
	}
	return n, nil
}

// renamed reports a different name for a file.
type renamed struct {
	os.FileInfo
	name string
}

func (r renamed) Name() string { return r.name }

// virtualDir describes a top-level folder.
type virtualDir struct {
	name string
	mode fs.FileMode
}

func dirInfo(name string, write bool) os.FileInfo {
	mode := fs.ModeDir | 0o555
	if write {
		mode = fs.ModeDir | 0o755
	}
	return virtualDir{name: name, mode: mode}
}

func (d virtualDir) Name() string       { return d.name }
func (d virtualDir) Size() int64        { return 0 }
func (d virtualDir) Mode() fs.FileMode  { return d.mode }
func (d virtualDir) ModTime() time.Time { return time.Time{} }
func (d virtualDir) IsDir() bool        { return true }
func (d virtualDir) Sys() any           { return nil }
