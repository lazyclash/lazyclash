package geodata

import (
	"context"
	"crypto/rand"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// LocalSource exposes only the manager's private snapshots to the running
// core. Never resolve a request path against the filesystem. Every family has
// a local URL, including absent files, since Mihomo fills omitted URLs from
// upstream defaults and may request any database used earlier in its lifetime.
type LocalSource struct {
	server *http.Server
	base   string
	port   int
	files  map[string]*localFile
}

type localFile struct {
	file *os.File
	size int64
	read atomic.Bool
}

func ServeLocal(ctx context.Context, paths map[string]string) (*LocalSource, error) {
	var lc net.ListenConfig
	listener, err := lc.Listen(ctx, "tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	address := listener.Addr().String()
	prefix := "/" + rand.Text() + "/"
	s := &LocalSource{base: "http://" + address + prefix, port: listener.Addr().(*net.TCPAddr).Port, files: make(map[string]*localFile)}
	for kind, path := range paths {
		snapshot, err := openSnapshot(path)
		if err != nil {
			listener.Close()
			s.Close()
			return nil, err
		}
		s.files[kind] = snapshot
	}
	s.server = &http.Server{
		ReadTimeout: 5 * time.Second, WriteTimeout: 30 * time.Second, MaxHeaderBytes: 8192,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodGet && r.Host == address {
				for kind, snapshot := range s.files {
					if r.RequestURI == prefix+kind {
						w.Header().Set("Content-Type", "application/octet-stream")
						w.Header().Set("Cache-Control", "no-store")
						w.Header().Set("Content-Length", strconv.FormatInt(snapshot.size, 10))
						snapshot.read.Store(true)
						_, _ = io.Copy(w, io.NewSectionReader(snapshot.file, 0, snapshot.size))
						return
					}
				}
			}
			http.NotFound(w, r)
		}),
	}
	s.server.SetKeepAlivesEnabled(false)
	go s.server.Serve(listener)
	return s, nil
}

func (s *LocalSource) Port() int { return s.port }

func openSnapshot(path string) (*localFile, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|unix.O_NOFOLLOW|unix.O_NONBLOCK, 0)
	if err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err == nil && info.Mode().IsRegular() && info.Size() <= 256<<20 {
		if st, ok := info.Sys().(*syscall.Stat_t); ok && st.Nlink == 1 {
			return &localFile{file: f, size: info.Size()}, nil
		}
	}
	f.Close()
	return nil, errors.New("unsafe local GEO snapshot")
}

func (s *LocalSource) URLs() map[string]string {
	urls := make(map[string]string)
	for _, asset := range Defaults() {
		urls[asset.Kind] = s.base + asset.Kind
	}
	return urls
}

func (s *LocalSource) Requested(kind string) bool {
	return s.files[kind] != nil && s.files[kind].read.Load()
}

func (s *LocalSource) Close() {
	if s.server != nil {
		s.server.Close()
	}
	for _, snapshot := range s.files {
		snapshot.file.Close()
	}
}
