package sandbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"sync"
	"time"
)

// Proxy is the egress proxy of a job (TD-1): it runs in the engine, listens on a Unix socket in the
// engine's run directory, and forwards HTTP CONNECT and plain HTTP requests to the hosts the Policy
// allows. It refuses IP literals and resolves names itself; a redirect reaches it as a new request, so
// one to a host off the list is refused (EC-6).
type Proxy struct {
	Policy Policy
	Log    *slog.Logger
	// Dial dials the target; nil uses a net.Dialer.
	Dial func(ctx context.Context, network, addr string) (net.Conn, error)

	srv *http.Server
	ln  net.Listener
}

// Listen starts serving on a new Unix socket at path.
func (p *Proxy) Listen(path string) error {
	ln, err := net.Listen("unix", path)
	if err != nil {
		return fmt.Errorf("listen on the egress proxy's socket: %w", err)
	}
	if err := os.Chmod(path, 0o600); err != nil {
		_ = ln.Close()
		return fmt.Errorf("restrict the egress proxy's socket: %w", err)
	}
	p.Serve(ln)
	return nil
}

// Serve serves on ln until Close.
func (p *Proxy) Serve(ln net.Listener) {
	if p.Dial == nil {
		d := &net.Dialer{Timeout: 30 * time.Second}
		p.Dial = d.DialContext
	}
	p.ln = ln
	p.srv = &http.Server{Handler: p, ReadHeaderTimeout: 30 * time.Second}
	go func() { _ = p.srv.Serve(ln) }()
}

// Close stops the proxy.
func (p *Proxy) Close() error {
	if p.srv == nil {
		return nil
	}
	return p.srv.Close()
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	host := r.URL.Hostname()
	if r.Method == http.MethodConnect {
		host, _, _ = net.SplitHostPort(r.Host)
	}
	if !p.Policy.Allows(host) {
		if p.Log != nil {
			p.Log.Info("sandbox: connection refused", "host", host)
		}
		http.Error(w, fmt.Sprintf("ai-harness sandbox: %q is not on the allowlist (sandbox.allow_domains in .ai-harness/project.yaml)", host), http.StatusForbidden)
		return
	}
	if r.Method == http.MethodConnect {
		p.connect(w, r)
		return
	}
	if r.URL.Scheme != "http" {
		http.Error(w, "ai-harness sandbox: only http:// requests and CONNECT are proxied", http.StatusBadRequest)
		return
	}
	p.forward(w, r)
}

func (p *Proxy) connect(w http.ResponseWriter, r *http.Request) {
	target, err := p.Dial(r.Context(), "tcp", r.Host)
	if err != nil {
		http.Error(w, "ai-harness sandbox: "+err.Error(), http.StatusBadGateway)
		return
	}
	hj, ok := w.(http.Hijacker)
	if !ok {
		_ = target.Close()
		http.Error(w, "ai-harness sandbox: cannot tunnel", http.StatusInternalServerError)
		return
	}
	client, buf, err := hj.Hijack()
	if err != nil {
		_ = target.Close()
		return
	}
	if _, err := client.Write([]byte("HTTP/1.1 200 Connection established\r\n\r\n")); err != nil {
		_ = client.Close()
		_ = target.Close()
		return
	}
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		_, _ = io.Copy(target, buf)
		closeWrite(target)
	}()
	go func() {
		defer wg.Done()
		_, _ = io.Copy(client, target)
		closeWrite(client)
	}()
	wg.Wait()
	_ = client.Close()
	_ = target.Close()
}

func closeWrite(c net.Conn) {
	if cw, ok := c.(interface{ CloseWrite() error }); ok {
		_ = cw.CloseWrite()
	}
}

func (p *Proxy) forward(w http.ResponseWriter, r *http.Request) {
	tr := &http.Transport{DialContext: p.Dial, Proxy: nil}
	defer tr.CloseIdleConnections()
	out := r.Clone(r.Context())
	out.RequestURI = ""
	out.Header.Del("Proxy-Connection")
	out.Header.Del("Proxy-Authorization")
	// The transport never follows a redirect: the client sends a new request, checked again.
	resp, err := tr.RoundTrip(out)
	if err != nil {
		if !errors.Is(err, context.Canceled) {
			http.Error(w, "ai-harness sandbox: "+err.Error(), http.StatusBadGateway)
		}
		return
	}
	defer func() { _ = resp.Body.Close() }()
	for k, vs := range resp.Header {
		for _, v := range vs {
			w.Header().Add(k, v)
		}
	}
	w.WriteHeader(resp.StatusCode)
	_, _ = io.Copy(w, resp.Body)
}
