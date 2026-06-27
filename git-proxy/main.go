// git-proxy is a transparent, credential-injecting reverse proxy for git's
// smart-HTTP protocol.
//
// It runs OUTSIDE a sandbox and lets a sandboxed agent push/pull a pinned set
// of repos without ever seeing a credential: the agent points its remote at
// this proxy over plaintext localhost HTTP, the proxy injects the token toward
// GitHub over TLS, and forwards only the git transport endpoints of pinned
// repos. The token lives in an env var (loaded from .env), never in the config.
package main

import (
	"encoding/base64"
	"flag"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"strings"

	toml "github.com/pelletier/go-toml/v2"
)

// Pin maps a request path the agent uses to the real upstream repo.
type Pin struct {
	Path     string `toml:"path"`
	Upstream string `toml:"upstream"`
}

// Config is the on-disk proxy configuration (lives in the project's .sb/).
type Config struct {
	Listen   string `toml:"listen"`
	TokenEnv string `toml:"token_env"`
	Pins     []Pin  `toml:"pin"`
}

// gitEndpoints is the exact set of smart-HTTP endpoints we forward. Anything
// else under a pinned repo path is rejected, so the proxy can't be steered into
// arbitrary upstream requests.
var gitEndpoints = map[string]bool{
	"/info/refs":        true,
	"/git-upload-pack":  true,
	"/git-receive-pack": true,
}

type route struct {
	prefix   string
	upstream *url.URL
}

func main() {
	cfgPath := flag.String("config", "", "path to the proxy config TOML")
	flag.Parse()
	if *cfgPath == "" {
		log.Fatal("git-proxy: -config is required")
	}

	data, err := os.ReadFile(*cfgPath)
	if err != nil {
		log.Fatalf("git-proxy: read config: %v", err)
	}
	var cfg Config
	if err := toml.Unmarshal(data, &cfg); err != nil {
		log.Fatalf("git-proxy: parse config: %v", err)
	}
	if cfg.Listen == "" {
		cfg.Listen = "127.0.0.1:8088"
	}
	if cfg.TokenEnv == "" {
		cfg.TokenEnv = "GIT_PROXY_TOKEN"
	}
	if len(cfg.Pins) == 0 {
		log.Fatal("git-proxy: config has no [[pin]] entries")
	}

	token := os.Getenv(cfg.TokenEnv)
	if token == "" {
		log.Fatalf("git-proxy: env %s is empty — set the token in .env", cfg.TokenEnv)
	}
	// GitHub accepts a PAT as the password with any username over Basic auth.
	authHeader := "Basic " + base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))

	routes := make([]route, 0, len(cfg.Pins))
	for _, p := range cfg.Pins {
		u, err := url.Parse(p.Upstream)
		if err != nil {
			log.Fatalf("git-proxy: bad upstream %q: %v", p.Upstream, err)
		}
		if u.Scheme != "https" {
			log.Fatalf("git-proxy: upstream %q must be https", p.Upstream)
		}
		routes = append(routes, route{prefix: strings.TrimRight(p.Path, "/"), upstream: u})
		log.Printf("git-proxy: pin %s -> %s", p.Path, p.Upstream)
	}

	proxy := &httputil.ReverseProxy{
		// Flush immediately so large packs stream instead of buffering.
		FlushInterval: -1,
		Director: func(req *http.Request) {
			r := req.Context().Value(routeKey{}).(matched)
			req.URL.Scheme = r.upstream.Scheme
			req.URL.Host = r.upstream.Host
			req.URL.Path = strings.TrimRight(r.upstream.Path, "/") + r.suffix
			req.Host = r.upstream.Host
			// Replace any client-supplied credentials with ours.
			req.Header.Set("Authorization", authHeader)
			req.Header.Del("Cookie")
		},
		ErrorLog: log.Default(),
	}

	handler := func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.Path, "..") {
			reject(w, r, "path traversal")
			return
		}
		for _, rt := range routes {
			if r.URL.Path != rt.prefix && !strings.HasPrefix(r.URL.Path, rt.prefix+"/") {
				continue
			}
			suffix := strings.TrimPrefix(r.URL.Path, rt.prefix)
			if !gitEndpoints[suffix] {
				reject(w, r, "non-git endpoint")
				return
			}
			log.Printf("git-proxy: FWD %s %s -> %s%s", r.Method, r.URL.Path, rt.upstream, suffix)
			ctx := contextWithRoute(r, matched{upstream: rt.upstream, suffix: suffix})
			proxy.ServeHTTP(w, r.WithContext(ctx))
			return
		}
		reject(w, r, "no matching pin")
	}

	log.Printf("git-proxy: listening on %s", cfg.Listen)
	srv := &http.Server{Addr: cfg.Listen, Handler: http.HandlerFunc(handler)}
	if err := srv.ListenAndServe(); err != nil {
		log.Fatalf("git-proxy: %v", err)
	}
}

func reject(w http.ResponseWriter, r *http.Request, reason string) {
	log.Printf("git-proxy: REJECT %s %s (%s)", r.Method, r.URL.Path, reason)
	http.Error(w, "not found", http.StatusNotFound)
}
