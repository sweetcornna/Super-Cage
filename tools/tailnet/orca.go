package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"time"
)

// 内置节点拥有私网地址。只允许托管的 Orca 使用固定的客机内部地址。
const orcaBackend = "127.0.0.2"

type orcaTarget struct {
	PID      int    `json:"pid"`
	Port     int    `json:"port"`
	BindMode string `json:"bind_mode"`
	Backend  string `json:"backend_ip"`
	BindIP   string `json:"bind_ip"`
	BootID   string `json:"boot_id"`
	ProcIno  uint64 `json:"proc_inode"`
}

type orcaListener struct {
	orcaTarget
	net.Listener
	clients map[net.Conn]bool
}

// 请求中不接受端口或目标地址。只向客机组件返回本节点地址和就绪端口。
func (n *node) orcaStatus(w http.ResponseWriter, r *http.Request) {
	n.mu.Lock()
	defer n.mu.Unlock()
	var ip string
	if n.client != nil {
		status, err := n.client.StatusWithoutPeers(r.Context())
		if err == nil && status.BackendState == "Running" {
			v4, _ := n.server.TailscaleIPs()
			if v4.Is4() {
				ip = v4.String()
			}
		}
	}
	n.syncOrca(ip != "")
	port := 0
	if n.orca != nil {
		port = n.orca.Port
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"ip": ip, "port": port})
}

// 调用方已持有 n.mu。断开、更新地址和停止服务都撤销现有连接。
func (n *node) closeOrca() {
	if n.orca != nil {
		_ = n.orca.Close()
		for c := range n.orca.clients {
			_ = c.Close()
		}
		n.orca = nil
	}
}

func (n *node) syncOrca(online bool) {
	if !online || n.server == nil {
		n.closeOrca()
		return
	}
	ip, _ := n.server.TailscaleIPs()
	if !ip.Is4() || !netip.MustParsePrefix("100.64.0.0/10").Contains(ip) {
		n.closeOrca()
		return
	}
	target, ok := managedOrca(ip.String())
	if !ok {
		n.closeOrca()
		return
	}
	if n.orca != nil && n.orca.orcaTarget == target {
		return
	}
	n.closeOrca()
	ln, err := n.server.Listen("tcp4", net.JoinHostPort(target.BindIP, strconv.Itoa(target.Port)))
	if err != nil {
		return
	}
	service := &orcaListener{target, ln, make(map[net.Conn]bool)}
	n.orca = service
	go func() {
		for {
			client, err := ln.Accept()
			if err != nil {
				return
			}
			go n.serveOrca(service, client)
		}
	}()
}

func (n *node) serveOrca(service *orcaListener, client net.Conn) {
	defer client.Close()
	backend, err := net.DialTimeout("tcp4", net.JoinHostPort(orcaBackend, strconv.Itoa(service.Port)), 3*time.Second)
	if err != nil {
		return
	}
	defer backend.Close()
	// 建立连接后再次检查监听者，防止服务已退出、端口被其他进程接管。
	target, ok := managedOrca(service.BindIP)
	if !ok || target != service.orcaTarget {
		return
	}
	n.mu.Lock()
	if n.orca != service {
		n.mu.Unlock()
		return
	}
	service.clients[client], service.clients[backend] = true, true
	n.mu.Unlock()
	defer func() {
		n.mu.Lock()
		delete(service.clients, client)
		delete(service.clients, backend)
		n.mu.Unlock()
	}()
	relayConnection(client, backend, client)
}
