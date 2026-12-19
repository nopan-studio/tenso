package main

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Control layer: starts/stops the detached "tenso serve" process and
// remembers its address in <dir>/ files, so any front end (GUI, shell) agrees.

var (
	dir   = envOr("TENSO_DIR", "/mnt/us/tenso")
	books = envOr("TENSO_BOOKS", "/mnt/us")
	ports = []int{8080, 8765, 8899, 9090, 9876, 18080}
)

func envOr(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}

type State struct {
	Running bool
	IP      string
	Port    int
	PIN     string
}

func pidFile() string  { return filepath.Join(dir, "server.pid") }
func infoFile() string { return filepath.Join(dir, "info.txt") }
func logFile() string  { return filepath.Join(dir, "server.log") }

// wifiIP returns the Kindle's LAN IPv4 ("" if none).
func wifiIP() string {
	if ifc, err := net.InterfaceByName("wlan0"); err == nil {
		if a := firstV4(ifc); a != "" {
			return a
		}
	}
	ifs, _ := net.Interfaces()
	for _, ifc := range ifs {
		if ifc.Flags&net.FlagLoopback != 0 || ifc.Flags&net.FlagUp == 0 {
			continue
		}
		if strings.HasPrefix(ifc.Name, "usb") || strings.HasPrefix(ifc.Name, "docker") {
			continue
		}
		if a := firstV4(&ifc); a != "" {
			return a
		}
	}
	return ""
}

func firstV4(ifc *net.Interface) string {
	addrs, _ := ifc.Addrs()
	for _, a := range addrs {
		if ipn, ok := a.(*net.IPNet); ok {
			if v4 := ipn.IP.To4(); v4 != nil && !v4.IsLoopback() {
				return v4.String()
			}
		}
	}
	return ""
}

// servePIDs finds every running "tenso serve" (or legacy bookserver) process except ourselves.
func servePIDs() []int {
	var out []int
	ents, _ := os.ReadDir("/proc")
	me := os.Getpid()
	for _, e := range ents {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid == me {
			continue
		}
		b, err := os.ReadFile(fmt.Sprintf("/proc/%d/cmdline", pid))
		if err != nil {
			continue
		}
		args := strings.Split(strings.TrimRight(string(b), "\x00"), "\x00")
		if len(args) == 0 {
			continue
		}
		base := filepath.Base(args[0])
		if strings.HasPrefix(base, "bookserver") {
			out = append(out, pid)
		} else if strings.HasPrefix(base, "tenso") && len(args) > 1 && args[1] == "serve" {
			out = append(out, pid)
		}
	}
	return out
}

func alive(pid int) bool {
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false
	}
	// state is the field after the closing paren; Z = zombie
	i := strings.LastIndex(string(b), ")")
	return i > 0 && len(b) > i+2 && b[i+2] != 'Z'
}

func readState() State {
	var st State
	pb, err := os.ReadFile(pidFile())
	if err != nil {
		return st
	}
	pid, _ := strconv.Atoi(strings.TrimSpace(string(pb)))
	if pid <= 0 || !alive(pid) {
		return st
	}
	ib, err := os.ReadFile(infoFile())
	if err != nil {
		return st
	}
	f := strings.Fields(string(ib))
	if len(f) < 3 {
		return st
	}
	st.Running = true
	st.IP = f[0]
	st.Port, _ = strconv.Atoi(f[1])
	st.PIN = f[2]
	if st.PIN == "-" {
		st.PIN = ""
	}
	if ip := wifiIP(); ip != "" {
		st.IP = ip // follow Wi-Fi address changes
	}
	return st
}

func sh(name string, args ...string) { exec.Command(name, args...).Run() }

func portFree(p int) bool {
	l, err := net.Listen("tcp", fmt.Sprintf(":%d", p))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

func killAll() {
	if pb, err := os.ReadFile(pidFile()); err == nil {
		if pid, _ := strconv.Atoi(strings.TrimSpace(string(pb))); pid > 0 && pid != os.Getpid() {
			syscall.Kill(pid, syscall.SIGTERM)
		}
	}
	for _, p := range servePIDs() {
		syscall.Kill(p, syscall.SIGTERM)
	}
	time.Sleep(600 * time.Millisecond)
	for _, p := range servePIDs() {
		syscall.Kill(p, syscall.SIGKILL)
	}
}

func startServer() (State, error) {
	if st := readState(); st.Running {
		return st, nil
	}
	killAll() // clear stale copies from earlier runs
	os.MkdirAll(dir, 0755)
	ip := wifiIP()
	if ip == "" {
		return State{}, fmt.Errorf("no wifi")
	}
	cfg := loadConfig()
	pin := ""
	switch cfg.PinMode {
	case "fixed":
		pin = cfg.FixedPin
	case "random":
		n, _ := rand.Int(rand.Reader, big.NewInt(9000))
		pin = strconv.Itoa(int(n.Int64()) + 1000)
	}
	tryPorts := ports
	if cfg.Port > 0 {
		tryPorts = append([]int{cfg.Port}, ports...)
	}
	exe, _ := os.Executable()
	lf, _ := os.OpenFile(logFile(), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0644)
	for _, p := range tryPorts {
		if !portFree(p) {
			continue
		}
		cmd := exec.Command(exe, "serve", "-addr", fmt.Sprintf(":%d", p), "-root", books, "-pin", pin, "-autostop", strconv.Itoa(cfg.AutoStop))
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Stdout, cmd.Stderr = lf, lf
		if err := cmd.Start(); err != nil {
			continue
		}
		done := make(chan struct{})
		go func() { cmd.Wait(); close(done) }()
		select {
		case <-done: // died straight away (port stolen?) -> try next
			continue
		case <-time.After(1200 * time.Millisecond):
		}
		os.WriteFile(pidFile(), []byte(strconv.Itoa(cmd.Process.Pid)), 0644)
		pinOut := pin
		if pinOut == "" {
			pinOut = "-"
		}
		os.WriteFile(infoFile(), []byte(fmt.Sprintf("%s %d %s\n", ip, p, pinOut)), 0644)
		if exec.Command("iptables", "-C", "INPUT", "-p", "tcp", "--dport", strconv.Itoa(p), "-j", "ACCEPT").Run() != nil {
			sh("iptables", "-I", "INPUT", "-p", "tcp", "--dport", strconv.Itoa(p), "-j", "ACCEPT")
		}
		if cfg.KeepAwake {
			sh("lipc-set-prop", "com.lab126.powerd", "preventScreenSaver", "1")
		}
		return State{true, ip, p, pin}, nil
	}
	return State{}, fmt.Errorf("could not start")
}

func stopServer() {
	st := readState()
	killAll()
	if st.Port > 0 {
		sh("iptables", "-D", "INPUT", "-p", "tcp", "--dport", strconv.Itoa(st.Port), "-j", "ACCEPT")
	}
	os.Remove(pidFile())
	os.Remove(infoFile())
	sh("lipc-set-prop", "com.lab126.powerd", "preventScreenSaver", "0")
}
