package main

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"tailscale.com/ipn/ipnstate"
	"tailscale.com/tsnet"
)

// peerIP runs under n.mu. A dial needs current peer membership, but not
// the UI snapshot (which also reads credentials and updates SSH files).
func (n *node) peerIP(ctx context.Context, host string) (string, error) {
	if n.server == nil {
		return "", errors.New("请先连接 Tailscale")
	}
	status, err := n.client.Status(ctx)
	if err != nil {
		return "", err
	}
	if status.BackendState != "Running" {
		return "", errors.New("请先连接 Tailscale")
	}
	if ip := findPeer(status, host); ip.IsValid() {
		return ip.String(), nil
	}
	return "", errors.New("设备未出现在当前 Tailscale 网络中")
}

// Select the same online-first, name-ordered match as the UI without
// copying and sorting its entire peer list on each dial.
func findPeer(status *ipnstate.Status, host string) netip.Addr {
	host = strings.TrimSuffix(host, ".")
	literal, _ := netip.ParseAddr(host)
	var best netip.Addr
	var bestName string
	var online bool
	for _, p := range status.Peer {
		name, ip := peerEndpoint(p)
		if !ip.IsValid() {
			continue
		}
		if literal.IsValid() {
			if ip == literal {
				return ip
			}
			continue
		}
		short, _, _ := strings.Cut(name, ".")
		if host == "" || (!strings.EqualFold(host, name) && !strings.EqualFold(host, short)) {
			continue
		}
		if !best.IsValid() || p.Online && !online || p.Online == online && name < bestName {
			best, bestName, online = ip, name, p.Online
		}
	}
	return best
}

// dialPeer is deliberately limited to visible tailnet peers. In particular the
// proxy never falls back to a guest/host socket for public, loopback or LAN IPs.
func (n *node) dialPeer(ctx context.Context, host, port string) (net.Conn, error) {
	return n.dialPeerOn(ctx, host, port, nil)
}

func (n *node) dialPeerOn(ctx context.Context, host, port string, expected *tsnet.Server) (net.Conn, error) {
	number, err := strconv.Atoi(port)
	if err != nil || number < 1 || number > 65535 {
		return nil, errors.New("invalid tailnet port")
	}
	n.mu.Lock()
	ts := n.server
	if expected != nil && expected != ts {
		n.mu.Unlock()
		return nil, errors.New("tailnet disconnected")
	}
	ip, err := n.peerIP(ctx, host)
	n.mu.Unlock()
	if err != nil {
		return nil, err
	}
	target := net.JoinHostPort(ip, port)
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	remote, err := ts.Dial(ctx, "tcp", target)
	if err != nil {
		return nil, err
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.server != ts {
		remote.Close()
		return nil, errors.New("tailnet disconnected")
	}
	n.connections[remote] = true
	return &peerConnection{Conn: remote, node: n, server: ts}, nil
}

type peerConnection struct {
	net.Conn
	node   *node
	server *tsnet.Server
}

func (c *peerConnection) Close() error {
	err := c.Conn.Close()
	c.node.mu.Lock()
	delete(c.node.connections, c.Conn)
	c.node.mu.Unlock()
	return err
}

func (c *peerConnection) CloseWrite() error {
	if tcp, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return tcp.CloseWrite()
	}
	return c.Close()
}

// A FIN in one direction must not discard bytes still flowing back. Both
// sockets stay tracked until both halves finish or the node revokes them.
func relayConnection(local net.Conn, remote net.Conn, input io.Reader) {
	copyHalf := func(dst net.Conn, src io.Reader) {
		if _, err := io.Copy(dst, src); err != nil {
			_ = dst.Close()
			return
		}
		if tcp, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = tcp.CloseWrite()
		} else {
			_ = dst.Close()
		}
	}
	done := make(chan struct{})
	go func() { copyHalf(remote, input); close(done) }()
	copyHalf(local, remote)
	<-done
}

func stripProxyHeaders(h http.Header) {
	for _, line := range h.Values("Connection") {
		for name := range strings.SplitSeq(line, ",") {
			h.Del(strings.TrimSpace(name))
		}
	}
	for _, name := range []string{"Connection", "Proxy-Connection", "Proxy-Authorization", "Proxy-Authenticate", "Keep-Alive", "TE", "Trailer", "Transfer-Encoding", "Upgrade"} {
		h.Del(name)
	}
}

func (n *node) proxyHTTP(w http.ResponseWriter, r *http.Request) {
	if !r.URL.IsAbs() || r.URL.Scheme != "http" || r.URL.User != nil || r.URL.Host != r.Host || r.URL.Fragment != "" {
		http.Error(w, "Expected an absolute HTTP proxy URL", http.StatusBadRequest)
		return
	}
	port := r.URL.Port()
	if port == "" {
		port = "80"
	}
	remote, err := n.dialPeer(r.Context(), r.URL.Hostname(), port)
	if err != nil {
		http.Error(w, "Tailnet device unavailable", http.StatusBadGateway)
		return
	}
	defer remote.Close()
	// One connection per request avoids keeping connections across a logout or
	// a device identity change. The node tracks it so disconnect closes streams.
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, ResponseHeaderTimeout: 15 * time.Second,
		DialContext: func(context.Context, string, string) (net.Conn, error) { return remote, nil },
	}
	defer transport.CloseIdleConnections()
	request := r.Clone(r.Context())
	request.RequestURI = ""
	request.Trailer = nil
	stripProxyHeaders(request.Header)
	response, err := transport.RoundTrip(request)
	if err != nil {
		http.Error(w, "Tailnet service did not respond", http.StatusBadGateway)
		return
	}
	defer response.Body.Close()
	stripProxyHeaders(response.Header)
	for key, values := range response.Header {
		w.Header()[key] = values
	}
	w.WriteHeader(response.StatusCode)
	_, _ = io.Copy(proxyResponseWriter{w}, response.Body)
}

// Flush incremental responses so tailnet web UIs can use SSE and streaming.
type proxyResponseWriter struct{ http.ResponseWriter }

func (w proxyResponseWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	if n > 0 {
		_ = http.NewResponseController(w.ResponseWriter).Flush()
	}
	return n, err
}
