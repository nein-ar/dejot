package ssg

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"time"
)

const watchInterval = 500 * time.Millisecond

// builder builds what load returns and remembers where it reads from
type builder struct {
	load func() (*Site, error)
	cfg  *Config
}

func (b *builder) build() error {
	site, err := b.load()
	if err != nil {
		return err
	}
	b.cfg = site.Config
	res, err := site.Build()
	if err != nil {
		return err
	}
	if !res.Skipped {
		log.Printf("%d pages, %d written, %d removed (%s)", res.Pages, res.Written, res.Removed, res.Duration.Round(time.Millisecond))
	}
	return nil
}

// watch builds again whenever a source changes, until the context ends or
// stop delivers an error
func (b *builder) watch(ctx context.Context, also []string, stop <-chan error) error {
	stamp := sourceStamp(b.cfg, also)
	tick := time.NewTicker(watchInterval)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return nil
		case err := <-stop:
			return err
		case <-tick.C:
			now := sourceStamp(b.cfg, also)
			if now == stamp {
				continue
			}
			stamp = now
			// a source half written is a passing error: say it and wait
			if err := b.build(); err != nil {
				log.Print(err)
			}
		}
	}
}

// Watch builds the site that load returns and builds it again whenever a source
// changes, until the context ends. Files in also are watched too, such as the
// configuration the loader reads.
func Watch(ctx context.Context, load func() (*Site, error), also ...string) error {
	b := &builder{load: load}
	if err := b.build(); err != nil {
		return err
	}
	return b.watch(ctx, also, nil)
}

// Serve is Watch with the output served on addr
func Serve(ctx context.Context, addr string, load func() (*Site, error), also ...string) error {
	b := &builder{load: load}
	if err := b.build(); err != nil {
		return err
	}
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	srv := &http.Server{Handler: outputHandler(b.cfg.OutputDir)}
	served := make(chan error, 1)
	go func() { served <- srv.Serve(listener) }()
	log.Printf("serving %s on http://%s", b.cfg.OutputDir, listener.Addr())
	err = b.watch(ctx, also, served)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return errors.Join(err, srv.Shutdown(context.Background()))
}

// outputHandler serves the built files, with the site 404 page for the
// missing ones as a static host does
func outputHandler(dir string) http.Handler {
	files := http.FileServer(http.Dir(dir))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := filepath.Join(dir, filepath.FromSlash(path.Clean("/"+r.URL.Path)))
		if _, err := os.Stat(name); os.IsNotExist(err) {
			if page, err := os.ReadFile(filepath.Join(dir, notFoundName+".html")); err == nil {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write(page)
				return
			}
		}
		files.ServeHTTP(w, r)
	})
}

// sourceStamp changes when a source file is added, removed or touched
func sourceStamp(cfg *Config, also []string) string {
	h := sha256.New()
	roots := append([]string{cfg.ContentDir, cfg.DataDir, cfg.LayoutsDir, cfg.StaticDir, cfg.ThemesDir}, cfg.StaticDirs...)
	for _, root := range append(roots, also...) {
		if root == "" {
			continue
		}
		// files that vanish while being walked show up as a change
		_ = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if p != root && isHidden(d.Name()) {
				if d.IsDir() {
					return fs.SkipDir
				}
				return nil
			}
			if info, err := d.Info(); err == nil && !d.IsDir() {
				fmt.Fprintf(h, "%s:%d:%d\x00", p, info.Size(), info.ModTime().UnixNano())
			}
			return nil
		})
	}
	return hexHash(h)
}
