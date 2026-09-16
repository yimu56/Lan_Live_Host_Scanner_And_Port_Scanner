package main

// 网络探测核心：CIDR 展开 / ICMP / TCP / 双探针存活 / ping / 端口扫描。
// 与 GUI 无关，纯逻辑层，便于复用与测试。

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const maxHosts = 1 << 20

var defaultQuickPorts = []int{22, 80, 443, 3389, 8080}

// ---------------------------------------------------------------------------
// CIDR 展开
// ---------------------------------------------------------------------------

func enumerateHosts(cidr string) ([]net.IP, int, error) {
	ip, ipnet, err := net.ParseCIDR(cidr)
	if err != nil {
		return nil, 0, fmt.Errorf("无效的 CIDR 网段 %q（示例：192.168.1.0/24）：%v", cidr, err)
	}
	ones, bits := ipnet.Mask.Size()
	if bits == 0 {
		return nil, 0, fmt.Errorf("无效的 CIDR 掩码：%s", cidr)
	}
	hostBits := bits - ones
	if hostBits > 20 {
		return nil, 0, fmt.Errorf("网段 %s 地址数量过多（2^%d），超出单次上限 %d，请改用更小的前缀", cidr, hostBits, maxHosts)
	}

	if ip.To4() != nil {
		start := binary.BigEndian.Uint32(ipnet.IP.To4())
		count := uint64(1) << uint(hostBits)
		if hostBits >= 1 && hostBits <= 30 {
			start++
			count -= 2
		}
		ips := make([]net.IP, 0, int(count))
		for i := uint64(0); i < count; i++ {
			b := make(net.IP, 4)
			binary.BigEndian.PutUint32(b, start+uint32(i))
			ips = append(ips, b)
		}
		return ips, ones, nil
	}

	base := ipnet.IP.To16()
	count := uint64(1) << uint(hostBits)
	ips := make([]net.IP, 0, int(count))
	for i := uint64(0); i < count; i++ {
		b := make(net.IP, 16)
		copy(b, base)
		rem := i
		for k := 15; k >= 0 && rem > 0; k-- {
			s := uint64(b[k]) + rem
			b[k] = byte(s)
			rem = s >> 8
		}
		ips = append(ips, b)
	}
	return ips, ones, nil
}

// ---------------------------------------------------------------------------
// ICMP
// ---------------------------------------------------------------------------

func icmpAvailable() bool {
	conn, err := net.DialTimeout("ip4:icmp", "127.0.0.1", time.Second)
	if err != nil {
		return false
	}
	conn.Close()
	return true
}

func checksum(b []byte) uint16 {
	var s uint32
	for i := 0; i+1 < len(b); i += 2 {
		s += uint32(b[i])<<8 | uint32(b[i+1])
	}
	if len(b)%2 == 1 {
		s += uint32(b[len(b)-1]) << 8
	}
	for s>>16 != 0 {
		s = (s & 0xffff) + (s >> 16)
	}
	return ^uint16(s)
}

func buildICMPEcho(id, seq int) []byte {
	p := make([]byte, 8+8)
	p[0] = 8
	binary.BigEndian.PutUint16(p[4:6], uint16(id))
	binary.BigEndian.PutUint16(p[6:8], uint16(seq))
	copy(p[8:], "SCANPROBE")
	binary.BigEndian.PutUint16(p[2:4], checksum(p))
	return p
}

func isEchoReply(b []byte, id, seq int) bool {
	if len(b) < 8 {
		return false
	}
	if b[0]>>4 == 4 {
		ihl := int(b[0]&0x0f) * 4
		if len(b) < ihl+8 {
			return false
		}
		b = b[ihl:]
	} else if b[0]>>4 == 6 {
		return false
	}
	if b[0] != 0 {
		return false
	}
	return int(binary.BigEndian.Uint16(b[4:6])) == id &&
		int(binary.BigEndian.Uint16(b[6:8])) == seq
}

func icmpEcho(ctx context.Context, ip net.IP, timeout time.Duration) (time.Duration, error) {
	conn, err := net.DialTimeout("ip4:icmp", ip.String(), timeout)
	if err != nil {
		return 0, err
	}
	defer conn.Close()

	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			conn.Close()
		case <-done:
		}
	}()

	id := os.Getpid() & 0xffff
	seq := 1
	start := time.Now()
	if _, err := conn.Write(buildICMPEcho(id, seq)); err != nil {
		return 0, err
	}
	deadline := time.Now().Add(timeout)
	if d, ok := ctx.Deadline(); ok && d.Before(deadline) {
		deadline = d
	}
	_ = conn.SetReadDeadline(deadline)

	buf := make([]byte, 512)
	for {
		n, err := conn.Read(buf)
		if err != nil {
			return 0, err
		}
		if isEchoReply(buf[:n], id, seq) {
			return time.Since(start), nil
		}
	}
}

// ---------------------------------------------------------------------------
// TCP
// ---------------------------------------------------------------------------

func tcpDial(ctx context.Context, host string, port int, timeout time.Duration) (time.Duration, error) {
	start := time.Now()
	d := net.Dialer{Timeout: timeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
	if err != nil {
		return 0, err
	}
	conn.Close()
	return time.Since(start), nil
}

// ---------------------------------------------------------------------------
// 双探针存活
// ---------------------------------------------------------------------------

type probeOut struct {
	rtt  time.Duration
	port int
}

func quickProbeHost(ctx context.Context, ip net.IP, timeout time.Duration, ports []int, useICMP bool) (alive bool, rtt time.Duration, open []int) {
	ch := make(chan probeOut, len(ports)+1)
	var wg sync.WaitGroup

	if useICMP {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if r, err := icmpEcho(ctx, ip, timeout); err == nil {
				ch <- probeOut{rtt: r, port: -1}
			}
		}()
	}
	for _, p := range ports {
		wg.Add(1)
		go func(port int) {
			defer wg.Done()
			if r, err := tcpDial(ctx, ip.String(), port, timeout); err == nil {
				ch <- probeOut{rtt: r, port: port}
			}
		}(p)
	}
	go func() { wg.Wait(); close(ch) }()

	var best time.Duration
	found := false
	for o := range ch {
		if !found || o.rtt < best {
			best = o.rtt
			found = true
		}
		if o.port != -1 {
			open = append(open, o.port)
		}
	}
	sort.Ints(open)
	return found, best, open
}

// ---------------------------------------------------------------------------
// Ping
// ---------------------------------------------------------------------------

type pingAttemptResult struct {
	rtt    time.Duration
	method string
	err    error
}

func pingAttempt(ctx context.Context, ip net.IP, timeout time.Duration, method string, tcpPort int, icmpOK bool) pingAttemptResult {
	m := strings.ToLower(method)
	if m == "auto" {
		if icmpOK {
			m = "icmp"
		} else {
			m = "tcp"
		}
	}
	if m == "icmp" {
		if !icmpOK {
			return pingAttemptResult{err: fmt.Errorf("ICMP 不可用（需要管理员/root 权限）")}
		}
		rtt, err := icmpEcho(ctx, ip, timeout)
		return pingAttemptResult{rtt: rtt, method: "ICMP", err: err}
	}
	if tcpPort < 1 || tcpPort > 65535 {
		tcpPort = 80
	}
	rtt, err := tcpDial(ctx, ip.String(), tcpPort, timeout)
	return pingAttemptResult{rtt: rtt, method: fmt.Sprintf("TCP:%d", tcpPort), err: err}
}

// ---------------------------------------------------------------------------
// 端口服务名
// ---------------------------------------------------------------------------

var serviceNames = map[int]string{
	20: "FTP-Data", 21: "FTP", 22: "SSH", 23: "Telnet", 25: "SMTP", 53: "DNS",
	67: "DHCP", 68: "DHCP", 69: "TFTP", 80: "HTTP", 110: "POP3", 123: "NTP",
	135: "MSRPC", 137: "NetBIOS", 138: "NetBIOS", 139: "NetBIOS", 143: "IMAP",
	161: "SNMP", 179: "BGP", 194: "IRC", 389: "LDAP", 443: "HTTPS", 445: "SMB",
	465: "SMTPS", 514: "Syslog", 587: "SMTP-Sub", 636: "LDAPS", 873: "Rsync",
	993: "IMAPS", 995: "POP3S", 1080: "SOCKS", 1433: "MSSQL", 1521: "Oracle",
	1701: "L2TP", 1723: "PPTP", 1900: "UPnP", 2049: "NFS", 2181: "ZooKeeper",
	2375: "Docker", 2376: "Docker-TLS", 3000: "HTTP-Alt", 3128: "Squid",
	3306: "MySQL", 3389: "RDP", 3690: "SVN", 4369: "Erlang", 5000: "UPnP/HTTP",
	5060: "SIP", 5061: "SIPS", 5432: "PostgreSQL", 5672: "AMQP", 5900: "VNC",
	5984: "CouchDB", 5985: "WinRM", 6379: "Redis", 6443: "K8s-API", 7001: "WebLogic",
	8000: "HTTP-Alt", 8009: "AJP", 8080: "HTTP-Alt", 8081: "HTTP-Alt", 8088: "HTTP-Alt",
	8443: "HTTPS-Alt", 8888: "HTTP-Alt", 9000: "HTTP-Alt", 9090: "Prometheus",
	9092: "Kafka", 9200: "Elasticsearch", 9300: "Elasticsearch", 11211: "Memcached",
	15672: "RabbitMQ-Mgmt", 27017: "MongoDB", 33890: "RDP-Alt", 50000: "SAP",
}

func serviceName(p int) string {
	if s, ok := serviceNames[p]; ok {
		return s
	}
	return ""
}

// ---------------------------------------------------------------------------
// 工具
// ---------------------------------------------------------------------------

func rttMillis(d time.Duration) float64 {
	return float64(d.Microseconds()) / 1000.0
}

func ms(v, def int) time.Duration {
	if v <= 0 {
		v = def
	}
	return time.Duration(v) * time.Millisecond
}

func parsePortList(s string) ([]int, error) {
	fields := strings.FieldsFunc(s, func(r rune) bool {
		return r == ',' || r == '，' || r == ' ' || r == ';' || r == '；'
	})
	if len(fields) == 0 {
		return nil, fmt.Errorf("端口列表为空")
	}
	seen := map[int]bool{}
	var out []int
	for _, f := range fields {
		p, err := strconv.Atoi(strings.TrimSpace(f))
		if err != nil || p < 1 || p > 65535 {
			return nil, fmt.Errorf("非法端口 %q", f)
		}
		if !seen[p] {
			seen[p] = true
			out = append(out, p)
		}
	}
	if len(out) > 20 {
		return nil, fmt.Errorf("快速探测端口最多 20 个，收到 %d 个", len(out))
	}
	sort.Ints(out)
	return out, nil
}
