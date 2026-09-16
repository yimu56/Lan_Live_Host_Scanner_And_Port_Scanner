package main

// Ping 与端口扫描对话框：以普通弹出窗口实现，便于与主消息循环共用。

import (
	"context"
	"fmt"
	"net"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"
)

const dlgClass = "HostScannerDlg"

func registerDialogClass(hInst uintptr) {
	var wc WNDCLASSEXW
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	wc.LpfnWndProc = syscall.NewCallback(dlgWndProc)
	wc.HInstance = hInst
	wc.HCursor, _, _ = procLoadCursorW.Call(0, IDC_ARROW)
	wc.HbrBackground = 0
	wc.LpszClassName = utf16Ptr(dlgClass)
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
}

// 当前活动的对话框句柄
var (
	hwndPingDlg uintptr
	hwndPortDlg uintptr
)

// ---------------------------------------------------------------------------
// Ping 对话框
// ---------------------------------------------------------------------------

func openPingDialog(ip string) {
	if hwndPingDlg != 0 {
		procSetFocus.Call(hwndPingDlg)
		return
	}
	pingTargetIP = ip
	atomic.StoreInt32(&pingRunning, 0)

	h, _, _ := procCreateWindowExW.Call(
		WS_EX_TOPMOST,
		uintptr(unsafe.Pointer(utf16Ptr(dlgClass))),
		uintptr(unsafe.Pointer(utf16Ptr("Ping 测试"))),
		WS_OVERLAPPEDWINDOW|WS_VISIBLE,
		uintptr(200), uintptr(160), uintptr(620), uintptr(440),
		hwndMain, 0, 0, 0,
	)
	hwndPingDlg = h
	buildPingDialog(h)
}

func buildPingDialog(hwnd uintptr) {
	f := createFont(14, false, "Microsoft YaHei")
	fb := createFont(14, true, "Microsoft YaHei")

	y := int32(10)
	setFont(createLabel("目标:", 12, y+4, 48, 20, hwnd, 0, false), f)
	target := createEdit(pingTargetIP, 60, y, 150, 24, hwnd, ID_P_TARGET)
	setFont(target, f)
	setFont(target, fb)

	setFont(createLabel("间隔(ms):", 222, y+4, 70, 20, hwnd, 0, false), f)
	setFont(createEditNum("1000", 292, y, 60, 24, hwnd, ID_P_INTERVAL), f)

	setFont(createLabel("超时(ms):", 360, y+4, 70, 20, hwnd, 0, false), f)
	setFont(createEditNum("1000", 430, y, 60, 24, hwnd, ID_P_TIMEOUT), f)

	setFont(createLabel("次数:", 500, y+4, 42, 20, hwnd, 0, false), f)
	setFont(createEditNum("4", 540, y, 50, 24, hwnd, ID_P_COUNT), f)

	y += 34
	setFont(createLabel("方式:", 12, y+4, 42, 20, hwnd, 0, false), f)
	cmb := createCombo(60, y, 150, 200, hwnd, ID_P_METHOD)
	setFont(cmb, f)
	comboAddString(cmb, "自动（ICMP 优先）")
	comboAddString(cmb, "ICMP")
	comboAddString(cmb, "TCP 端口探测")
	comboSetCurSel(cmb, 0)

	setFont(createLabel("TCP端口:", 222, y+4, 66, 20, hwnd, 0, false), f)
	setFont(createEditNum("80", 292, y, 60, 24, hwnd, ID_P_TCPPORT), f)

	btnStart := createButton("开始", 360, y-2, 80, 28, hwnd, ID_P_BTN_START, true)
	setFont(btnStart, fb)
	btnStop := createButton("停止", 448, y-2, 80, 28, hwnd, ID_P_BTN_STOP, false)
	setFont(btnStop, f)
	enableWindow(btnStop, false)

	y += 36
	note := ""
	if !icmpOK {
		note = "注意：当前无 ICMP 权限，自动方式将使用 TCP 探测。"
	}
	setFont(createLabel(note, 12, y, 590, 18, hwnd, 0, false), f)

	y += 24
	output := createEditMulti("", 12, y, 590, 250, hwnd, ID_P_OUTPUT, true)
	setFont(output, createFont(13, false, "Consolas"))

	y += 258
	setFont(createLabel("", 12, y, 590, 40, hwnd, ID_P_SUMMARY, false), fb)
}

// ---------------------------------------------------------------------------
// 端口扫描对话框
// ---------------------------------------------------------------------------

func openPortDialog(ip string) {
	if hwndPortDlg != 0 {
		procSetFocus.Call(hwndPortDlg)
		return
	}
	portTargetIP = ip
	atomic.StoreInt32(&portRunning, 0)

	h, _, _ := procCreateWindowExW.Call(
		WS_EX_TOPMOST,
		uintptr(unsafe.Pointer(utf16Ptr(dlgClass))),
		uintptr(unsafe.Pointer(utf16Ptr("端口扫描"))),
		WS_OVERLAPPEDWINDOW|WS_VISIBLE,
		uintptr(220), uintptr(180), uintptr(640), uintptr(460),
		hwndMain, 0, 0, 0,
	)
	hwndPortDlg = h
	buildPortDialog(h)
}

func buildPortDialog(hwnd uintptr) {
	f := createFont(14, false, "Microsoft YaHei")
	fb := createFont(14, true, "Microsoft YaHei")

	y := int32(10)
	setFont(createLabel("目标:", 12, y+4, 48, 20, hwnd, 0, false), f)
	target := createEdit(portTargetIP, 60, y, 150, 24, hwnd, ID_S_TARGET)
	setFont(target, fb)

	setFont(createLabel("起始:", 222, y+4, 42, 20, hwnd, 0, false), f)
	setFont(createEditNum("1", 264, y, 60, 24, hwnd, ID_S_START), f)

	setFont(createLabel("结束:", 332, y+4, 42, 20, hwnd, 0, false), f)
	setFont(createEditNum("1024", 374, y, 60, 24, hwnd, ID_S_END), f)

	setFont(createLabel("超时(ms):", 442, y+4, 66, 20, hwnd, 0, false), f)
	setFont(createEditNum("300", 508, y, 60, 24, hwnd, ID_S_TIMEOUT), f)

	setFont(createLabel("并发:", 12, y+40, 42, 20, hwnd, 0, false), f)
	setFont(createEditNum("300", 60, y+36, 60, 24, hwnd, ID_S_CONC), f)

	btnStart := createButton("开始", 140, y+34, 80, 28, hwnd, ID_S_BTN_START, true)
	setFont(btnStart, fb)
	btnStop := createButton("停止", 228, y+34, 80, 28, hwnd, ID_S_BTN_STOP, false)
	setFont(btnStop, f)
	enableWindow(btnStop, false)

	// 进度条
	y += 70
	prog := createProgress(12, y, 600, 14, hwnd, ID_S_PROG, false)
	progressSetRange(prog, 0, 100)

	y += 24
	output := createEditMulti("", 12, y, 600, 260, hwnd, ID_S_OUTPUT, true)
	setFont(output, createFont(13, false, "Consolas"))

	y += 268
	setFont(createLabel("", 12, y, 600, 40, hwnd, ID_S_SUMMARY, false), fb)
}

// ---------------------------------------------------------------------------
// 对话框消息处理
// ---------------------------------------------------------------------------

func dlgWndProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case WM_ERASEBKGND:
		return 1
	case WM_PAINT:
		var ps PAINTSTRUCT
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		cw, ch := getClientRect(hwnd)
		bg := makeBrush(cPanel)
		var r RECT
		r.Right, r.Bottom = cw, ch
		procFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), bg)
		procDeleteObject.Call(bg)
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_COMMAND:
		cmd := uint32(w & 0xffff)
		if hwnd == hwndPingDlg {
			switch cmd {
			case ID_P_BTN_START:
				startPing(hwnd)
			case ID_P_BTN_STOP:
				if pingCancel != nil {
					pingCancel()
				}
			}
		} else if hwnd == hwndPortDlg {
			switch cmd {
			case ID_S_BTN_START:
				startPortScan(hwnd)
			case ID_S_BTN_STOP:
				if portCancel != nil {
					portCancel()
				}
			}
		}
		return 0
	case WM_PING_START, WM_PING_RESULT, WM_PING_DONE:
		return pingDlgProc(hwnd, msg, w, l)
	case WM_PORT_START, WM_PORT_RESULT, WM_PORT_PROG, WM_PORT_DONE:
		return portDlgProc(hwnd, msg, w, l)
	case WM_CLOSE:
		if hwnd == hwndPingDlg {
			if pingCancel != nil {
				pingCancel()
			}
			hwndPingDlg = 0
		} else if hwnd == hwndPortDlg {
			if portCancel != nil {
				portCancel()
			}
			hwndPortDlg = 0
		}
		procDestroyWindow.Call(hwnd)
		return 0
	case WM_DESTROY:
		if hwnd == hwndPingDlg {
			hwndPingDlg = 0
		} else if hwnd == hwndPortDlg {
			hwndPortDlg = 0
		}
		return 0
	}
	return defWindowProc(hwnd, msg, w, l)
}

// ---------------------------------------------------------------------------
// Ping 逻辑
// ---------------------------------------------------------------------------

func startPing(hwnd uintptr) {
	if atomic.LoadInt32(&pingRunning) == 1 {
		return
	}
	ipStr := strings.TrimSpace(getWindowText(getDlgItem(hwnd, ID_P_TARGET)))
	ip := net.ParseIP(ipStr)
	if ip == nil {
		msgBox("无效的 IP 地址: " + ipStr)
		return
	}
	interval := getDlgItemInt(hwnd, ID_P_INTERVAL, true)
	timeout := getDlgItemInt(hwnd, ID_P_TIMEOUT, true)
	count := getDlgItemInt(hwnd, ID_P_COUNT, true)
	methodSel := comboGetCurSel(getDlgItem(hwnd, ID_P_METHOD))
	tcpPort := getDlgItemInt(hwnd, ID_P_TCPPORT, true)
	if interval <= 0 {
		interval = 1000
	}
	if timeout <= 0 {
		timeout = 1000
	}
	if count <= 0 {
		count = 4
	}
	method := "auto"
	switch methodSel {
	case 1:
		method = "icmp"
	case 2:
		method = "tcp"
	}

	out := getDlgItem(hwnd, ID_P_OUTPUT)
	setWindowText(out, "")
	summary := getDlgItem(hwnd, ID_P_SUMMARY)
	setWindowText(summary, "")
	enableWindow(getDlgItem(hwnd, ID_P_BTN_START), false)
	enableWindow(getDlgItem(hwnd, ID_P_BTN_STOP), true)

	atomic.StoreInt32(&pingRunning, 1)
	ctx, cancel := context.WithCancel(context.Background())
	pingCancel = cancel

	go runPingLoop(hwnd, ip, method, tcpPort, count, interval, timeout, ctx)
}

// runPingLoop 在独立协程中执行 ping 循环（独立函数，避免闭包解析问题）。
func runPingLoop(hwnd uintptr, ip net.IP, method string, tcpPort, count, interval, timeout int, ctx context.Context) {
	var sent, recv int
	var totalMs, minMs, maxMs float64
	have := false

	defer func() {
		atomic.StoreInt32(&pingRunning, 0)
		// 写入全局汇总，供 WM_PING_DONE 使用
		pingStatMu.Lock()
		pingStat = pingSummary{Sent: sent, Recv: recv, Min: minMs, Max: maxMs, Avg: avgOrZero(totalMs, recv), Have: have}
		pingStatMu.Unlock()
		postMessage(hwnd, WM_PING_DONE, 0, 0)
	}()
	postMessage(hwnd, WM_PING_START, uintptr(count), 0)

	intervalDur := ms(interval, 1000)
	timeoutDur := ms(timeout, 1000)
	next := time.Now()
	out := getDlgItem(hwnd, ID_P_OUTPUT)

	for seq := 1; seq <= count; seq++ {
		if d := time.Until(next); d > 0 {
			select {
			case <-ctx.Done():
				return
			case <-time.After(d):
			}
		}
		sent++
		r := pingAttempt(ctx, ip, timeoutDur, method, tcpPort, icmpOK)
		line := ""
		if r.err == nil {
			recv++
			m := rttMillis(r.rtt)
			totalMs += m
			if !have || m < minMs {
				minMs = m
			}
			if !have || m > maxMs {
				maxMs = m
			}
			have = true
			line = fmt.Sprintf("[%d] %s  %.2f ms", seq, r.method, m)
		} else {
			line = fmt.Sprintf("[%d] %s  失败: %s", seq, r.method, r.err.Error())
		}
		appendOutput(out, line+"\r\n")
		if ctx.Err() != nil {
			return
		}
		next = next.Add(intervalDur)
	}
}

func avgOrZero(total float64, n int) float64 {
	if n == 0 {
		return 0
	}
	return total / float64(n)
}

// 全局 ping 汇总数据（用于 WM_PING_DONE 时更新）
type pingSummary struct {
	Sent, Recv    int
	Min, Max, Avg float64
	Have          bool
}

var (
	pingStatMu sync.Mutex
	pingStat   pingSummary
)

func appendOutput(hwnd uintptr, text string) {
	// 追加文本到编辑框（简化：直接替换）
	cur := getWindowText(hwnd)
	setWindowText(hwnd, cur+text)
	// 滚动到底部
	procSendMessageW.Call(hwnd, 0x00B7 /*WM_VSCROLL*/, 7 /*SB_BOTTOM*/, 0)
}

func pingDlgProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case WM_PING_DONE:
		pingStatMu.Lock()
		st := pingStat
		pingStatMu.Unlock()
		summary := getDlgItem(hwnd, ID_P_SUMMARY)
		lossPct := 0.0
		if st.Sent > 0 {
			lossPct = float64(st.Sent-st.Recv) / float64(st.Sent) * 100
		}
		txt := fmt.Sprintf("已发送 %d，成功 %d，丢包 %.1f%%", st.Sent, st.Recv, lossPct)
		if st.Have {
			txt += fmt.Sprintf("   最小/最大/平均: %.2f / %.2f / %.2f ms", st.Min, st.Max, st.Avg)
		}
		setWindowText(summary, txt)
		enableWindow(getDlgItem(hwnd, ID_P_BTN_START), true)
		enableWindow(getDlgItem(hwnd, ID_P_BTN_STOP), false)
		return 0
	}
	return defWindowProc(hwnd, msg, w, l)
}

// ---------------------------------------------------------------------------
// 端口扫描逻辑
// ---------------------------------------------------------------------------

func startPortScan(hwnd uintptr) {
	if atomic.LoadInt32(&portRunning) == 1 {
		return
	}
	ipStr := strings.TrimSpace(getWindowText(getDlgItem(hwnd, ID_S_TARGET)))
	ip := net.ParseIP(ipStr)
	if ip == nil {
		msgBox("无效的 IP 地址: " + ipStr)
		return
	}
	start := getDlgItemInt(hwnd, ID_S_START, true)
	end := getDlgItemInt(hwnd, ID_S_END, true)
	timeout := getDlgItemInt(hwnd, ID_S_TIMEOUT, true)
	conc := getDlgItemInt(hwnd, ID_S_CONC, true)
	if start < 1 || end > 65535 || start > end {
		msgBox("端口范围无效：应为 1-65535 且起始 ≤ 结束")
		return
	}
	if timeout <= 0 {
		timeout = 300
	}
	if conc <= 0 {
		conc = 300
	}
	if conc > end-start+1 {
		conc = end - start + 1
	}

	out := getDlgItem(hwnd, ID_S_OUTPUT)
	setWindowText(out, "")
	setWindowText(getDlgItem(hwnd, ID_S_SUMMARY), "")
	progressSetPos(getDlgItem(hwnd, ID_S_PROG), 0)
	enableWindow(getDlgItem(hwnd, ID_S_BTN_START), false)
	enableWindow(getDlgItem(hwnd, ID_S_BTN_STOP), true)

	atomic.StoreInt32(&portRunning, 1)
	ctx, cancel := context.WithCancel(context.Background())
	portCancel = cancel

	go func() {
		defer func() {
			atomic.StoreInt32(&portRunning, 0)
			postMessage(hwnd, WM_PORT_DONE, 0, 0)
		}()

		total := end - start + 1
		timeoutDur := ms(timeout, 300)
		var found []string
		var foundMu sync.Mutex
		var scanned int64

		jobs := make(chan int)
		var wg sync.WaitGroup
		for w := 0; w < conc; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for idx := range jobs {
					if ctx.Err() != nil {
						return
					}
					port := start + idx
					rtt, err := tcpDial(ctx, ip.String(), port, timeoutDur)
					n := atomic.AddInt64(&scanned, 1)
					if err == nil {
						svc := serviceName(port)
						line := fmt.Sprintf("%d\t%s\t%.2f ms", port, svc, rttMillis(rtt))
						foundMu.Lock()
						found = append(found, line)
						foundMu.Unlock()
						appendOutput(out, line+"\r\n")
					}
					if n%128 == 0 || n == int64(total) {
						postMessage(hwnd, WM_PORT_PROG, uintptr(n), uintptr(total))
					}
				}
			}()
		}
		go func() {
			defer close(jobs)
			for idx := 0; idx < total; idx++ {
				select {
				case jobs <- idx:
				case <-ctx.Done():
					return
				}
			}
		}()
		wg.Wait()

		foundMu.Lock()
		summary := fmt.Sprintf("共扫描 %d 个端口，开放 %d 个。", total, len(found))
		foundMu.Unlock()
		setWindowText(getDlgItem(hwnd, ID_S_SUMMARY), summary)
	}()
}

func portDlgProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case WM_PORT_PROG:
		scanned := int(w)
		total := int(l)
		if total > 0 {
			pct := scanned * 100 / total
			progressSetPos(getDlgItem(hwnd, ID_S_PROG), pct)
		}
		return 0
	case WM_PORT_DONE:
		enableWindow(getDlgItem(hwnd, ID_S_BTN_START), true)
		enableWindow(getDlgItem(hwnd, ID_S_BTN_STOP), false)
		return 0
	}
	return defWindowProc(hwnd, msg, w, l)
}
