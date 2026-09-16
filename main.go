package main

// 主程序：原生 Win32 窗口 + 扫描引擎 + 网格/列表可视化 + 右键菜单 + 对话框。

import (
	"context"
	"fmt"
	"net"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"unsafe"
)

// ---------------------------------------------------------------------------
// 控件 ID
// ---------------------------------------------------------------------------

const (
	ID_EDIT_CIDR    = 1001
	ID_EDIT_PORTS   = 1002
	ID_EDIT_TIMEOUT = 1003
	ID_EDIT_CONC    = 1004
	ID_BTN_SCAN     = 1005
	ID_BTN_STOP     = 1006
	ID_LBL_STATUS   = 1007
	ID_PROG         = 1008
	ID_GRID         = 1009
	ID_LV_HOSTS     = 1010
	ID_LBL_LEGEND   = 1011
	ID_LBL_SEL      = 1012
	ID_LBL_COUNT    = 1013

	// 对话框
	ID_DLG_PING = 2000
	ID_DLG_PORT = 3000

	// Ping 对话框控件
	ID_P_TARGET    = 2100
	ID_P_INTERVAL  = 2101
	ID_P_TIMEOUT   = 2102
	ID_P_COUNT     = 2103
	ID_P_METHOD    = 2104
	ID_P_TCPPORT   = 2105
	ID_P_BTN_START = 2106
	ID_P_BTN_STOP  = 2107
	ID_P_OUTPUT    = 2108
	ID_P_SUMMARY   = 2109

	// 端口扫描对话框控件
	ID_S_TARGET    = 3100
	ID_S_START     = 3101
	ID_S_END       = 3102
	ID_S_TIMEOUT   = 3103
	ID_S_CONC      = 3104
	ID_S_BTN_START = 3105
	ID_S_BTN_STOP  = 3106
	ID_S_OUTPUT    = 3107
	ID_S_SUMMARY   = 3108
	ID_S_PROG      = 3109

	// 右键菜单
	ID_MENU_PING = 4001
	ID_MENU_PORT = 4002
	ID_MENU_COPY = 4003
)

// 自定义消息
const (
	WM_SCAN_PROGRESS = WM_APP + 10
	WM_SCAN_DONE     = WM_APP + 11
	WM_SCAN_HOST     = WM_APP + 12
	WM_GRID_SEL      = WM_APP + 1
	WM_GRID_MENU     = WM_APP + 2
	WM_GRID_HOVER    = WM_APP + 3
	WM_GRID_DBLCLK   = WM_APP + 4
	WM_PING_RESULT   = WM_APP + 20
	WM_PING_DONE     = WM_APP + 21
	WM_PING_START    = WM_APP + 22
	WM_PORT_RESULT   = WM_APP + 30
	WM_PORT_DONE     = WM_APP + 31
	WM_PORT_START    = WM_APP + 32
	WM_PORT_PROG     = WM_APP + 33
)

const mainClass = "HostScannerMainWnd"

// ---------------------------------------------------------------------------
// 全局 UI 状态
// ---------------------------------------------------------------------------

var (
	hwndMain   uintptr
	hwndGrid   uintptr
	hwndLv     uintptr
	hwndProg   uintptr
	hwndStatus uintptr
	hwndCount  uintptr
	hwndSel    uintptr

	uiFont, uiFontBold, uiFontSmall uintptr

	// 扫描状态
	scanRunning int32 // 原子：是否在扫描
	scanCancel  context.CancelFunc
	scanCIDR    string
	scanTotal   int
	scanDone    int64 // 原子：已完成扫描的主机数
	aliveCount  int64
	aliveList   []string // 已存活 IP（排序后）
	aliveMu     sync.Mutex

	// 对话框状态
	pingRunning  int32
	portRunning  int32
	pingCancel   context.CancelFunc
	portCancel   context.CancelFunc
	pingTargetIP string
	portTargetIP string
	icmpOK       bool

	// 右键菜单目标
	menuIP string

	// 网格悬停的格子编号（1..254，-1 表示未悬停）
	uiHoverIdx = -1
)

// ---------------------------------------------------------------------------
// 入口
// ---------------------------------------------------------------------------

func main() {
	// 关键：锁定 OS 线程，确保窗口创建与消息循环在同一线程。
	// Go runtime 可能在不同 OS 线程调度 goroutine，而 Windows 消息队列绑定线程，
	// 不锁会导致 GetMessageW 收不到消息 → 窗口无响应。
	runtime.LockOSThread()

	icmpOK = icmpAvailable()

	hInst, _, _ := kernel32.NewProc("GetModuleHandleW").Call(0)

	// 初始化通用控件
	var icc INITCOMMONCONTROLSEX
	icc.DwSize = uint32(unsafe.Sizeof(icc))
	icc.DwICC = ICC_LISTVIEW_CLASSES | ICC_STANDARD_CLASSES | ICC_BAR_CLASSES
	procInitCommonControlsEx.Call(uintptr(unsafe.Pointer(&icc)))

	registerMainClass(hInst)
	registerGridClass(hInst)
	registerDialogClass(hInst)

	hwndMain = createMainWindow(hInst)
	if hwndMain == 0 {
		msgBox("窗口创建失败")
		os.Exit(1)
	}

	procShowWindow.Call(hwndMain, SW_SHOWNORMAL)
	procUpdateWindow.Call(hwndMain)

	messageLoop()
}

func registerMainClass(hInst uintptr) {
	var wc WNDCLASSEXW
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	wc.LpfnWndProc = syscall.NewCallback(mainWndProc)
	wc.HInstance = hInst
	wc.HCursor, _, _ = procLoadCursorW.Call(0, IDC_ARROW)
	wc.HbrBackground = 0
	wc.LpszClassName = utf16Ptr(mainClass)
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
}

func createMainWindow(hInst uintptr) uintptr {
	title := "主机扫描器 - 网络存活探测"
	// 高度取 780：默认尺寸下网格 16 行可完整显示（30px 格子，不再裁掉最后两行）
	h, _, _ := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(utf16Ptr(mainClass))),
		uintptr(unsafe.Pointer(utf16Ptr(title))),
		WS_OVERLAPPEDWINDOW|WS_VISIBLE,
		uintptr(100), uintptr(100), uintptr(1240), uintptr(780),
		0, 0, hInst, 0,
	)
	return h
}

// ---------------------------------------------------------------------------
// 主窗口布局
// ---------------------------------------------------------------------------

func layoutMain(hwnd uintptr) {
	w, h := getClientRect(hwnd)
	_ = w

	uiFont = createFont(14, false, "Microsoft YaHei")
	uiFontBold = createFont(14, true, "Microsoft YaHei")
	uiFontSmall = createFont(12, false, "Microsoft YaHei")

	// 顶部控制区
	y := int32(10)
	setFont(createLabel("目标网段:", 12, y+4, 70, 20, hwnd, 0, false), uiFont)
	editCIDR := createEdit("192.168.1.0/24", 84, y, 160, 24, hwnd, ID_EDIT_CIDR)
	setFont(editCIDR, uiFont)

	setFont(createLabel("端口:", 252, y+4, 40, 20, hwnd, 0, false), uiFont)
	editPorts := createEdit("22,80,443,3389,8080", 292, y, 160, 24, hwnd, ID_EDIT_PORTS)
	setFont(editPorts, uiFont)

	setFont(createLabel("超时(ms):", 460, y+4, 66, 20, hwnd, 0, false), uiFont)
	editTO := createEditNum("1000", 526, y, 60, 24, hwnd, ID_EDIT_TIMEOUT)
	setFont(editTO, uiFont)

	setFont(createLabel("并发:", 594, y+4, 40, 20, hwnd, 0, false), uiFont)
	editConc := createEditNum("100", 634, y, 50, 24, hwnd, ID_EDIT_CONC)
	setFont(editConc, uiFont)

	btnScan := createButton("开始扫描", 692, y-1, 96, 28, hwnd, ID_BTN_SCAN, true)
	setFont(btnScan, uiFontBold)
	btnStop := createButton("停止", 792, y-1, 72, 28, hwnd, ID_BTN_STOP, false)
	setFont(btnStop, uiFont)
	enableWindow(btnStop, false)

	// 状态栏
	y += 36
	hwndStatus = createLabel("就绪。输入网段后点击「开始扫描」。", 12, y, w-24, 20, hwnd, ID_LBL_STATUS, false)
	setFont(hwndStatus, uiFontSmall)

	// 进度条
	y += 26
	hwndProg = createProgress(12, y, w-24, 14, hwnd, ID_PROG, false)
	progressSetRange(hwndProg, 0, 100)

	// 主体：左网格 + 右列表
	y += 24
	leftW := gridPrefWidth() // 由网格的设计几何推导，避免两处硬编码走偏
	rightX := leftW + 12

	// 网格标签
	setFont(createLabel("主机存活网格（1-254）", 12, y, 200, 18, hwnd, 0, false), uiFontSmall)
	// 图例
	legend := createLabel("图例: 绿=存活  亮绿=存活+端口  灰=离线  蓝框=选中  浅框=悬停", 200, y, 380, 18, hwnd, ID_LBL_LEGEND, false)
	setFont(legend, uiFontSmall)

	y += 24
	gridH := h - y - 34 // 底部预留 34px 给计数/选中信息标签
	hwndGrid = createWindowEx(WS_EX_CLIENTEDGE, gridClassName, "", WS_CHILD|WS_VISIBLE, 12, y, leftW, gridH, hwnd, ID_GRID)

	// 右侧：存活主机列表
	lvLabel := createLabel("存活主机", rightX, y-24, 200, 18, hwnd, 0, false)
	setFont(lvLabel, uiFontSmall)
	hwndLv = createListView(rightX, y, w-rightX-12, gridH, hwnd, ID_LV_HOSTS)
	listViewSetExtendedStyle(hwndLv)
	lvW := w - rightX - 12
	listViewAddColumn(hwndLv, 0, "IP 地址", int(lvW*25/100))
	listViewAddColumn(hwndLv, 1, "延迟(ms)", int(lvW*15/100))
	listViewAddColumn(hwndLv, 2, "开放端口", int(lvW*58/100))
	setFont(hwndLv, uiFont)

	// 底部：选中信息 + 存活计数
	hwndCount = createLabel("存活: 0", 12, h-24, 120, 20, hwnd, ID_LBL_COUNT, false)
	setFont(hwndCount, uiFontBold)
	hwndSel = createLabel("未选中主机", 140, h-24, w-160, 20, hwnd, ID_LBL_SEL, false)
	setFont(hwndSel, uiFontSmall)
}

// ---------------------------------------------------------------------------
// 主窗口消息处理
// ---------------------------------------------------------------------------

func mainWndProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case WM_CREATE:
		layoutMain(hwnd)
		return 0
	case WM_ERASEBKGND:
		return 1
	case WM_PRINTCLIENT:
		// 把客户区背景画到调用方给的 DC（截图/打印/DWM 合成兜底都走这里）
		w, h := getClientRect(hwnd)
		fillRect(uintptr(w), RECT{0, 0, w, h}, brush(cBG))
		return 0
	case WM_PAINT:
		var ps PAINTSTRUCT
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		w, h := getClientRect(hwnd)
		fillRect(hdc, RECT{0, 0, w, h}, brush(cBG)) // 复用缓存画刷，不再每帧新建/销毁
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_COMMAND:
		return handleCommand(hwnd, w, l)
	case WM_GRID_SEL:
		idx := int(w)
		if idx >= 1 && idx <= 254 {
			refreshInfoLabel()
			gridSyncList(idx) // 选中网格格子的同时高亮右侧列表对应行
		}
		return 0
	case WM_GRID_HOVER:
		uiHoverIdx = int(int32(w)) // -1 表示鼠标已离开网格
		refreshInfoLabel()
		return 0
	case WM_GRID_MENU:
		idx := int(w)
		if idx >= 1 && idx <= 254 {
			gridMu.Lock()
			gh := gridData[idx]
			gridMu.Unlock()
			showContextMenu(hwnd, gh)
		}
		return 0
	case WM_GRID_DBLCLK:
		idx := int(w)
		if idx >= 1 && idx <= 254 {
			gridMu.Lock()
			gh := gridData[idx]
			gridMu.Unlock()
			if gh.ip != "" {
				openPingDialog(gh.ip)
			}
		}
		return 0
	case WM_CONTEXTMENU:
		// 列表控件右键
		if uintptr(w) == hwndLv {
			row := listViewGetSelected(hwndLv)
			aliveMu.Lock()
			n := len(aliveList)
			var ip string
			if row >= 0 && row < n {
				ip = aliveList[row]
			}
			aliveMu.Unlock()
			if ip != "" {
				menuIP = ip
				showMenuAtCursor(hwnd)
			}
		}
		return 0
	case WM_SCAN_PROGRESS:
		updateScanProgress()
		return 0
	case WM_SCAN_HOST:
		// 新增存活主机：仅重绘网格 + 更新计数，列表待扫描结束时统一刷新
		invalidateRect(hwndGrid, false)
		refreshInfoLabel()
		return 0
	case WM_SCAN_DONE:
		finishScan()
		return 0
	case WM_PING_START, WM_PING_RESULT, WM_PING_DONE:
		return pingDlgProc(getDlgItem(hwnd, ID_DLG_PING), msg, w, l)
	case WM_PORT_START, WM_PORT_RESULT, WM_PORT_PROG, WM_PORT_DONE:
		return portDlgProc(getDlgItem(hwnd, ID_DLG_PORT), msg, w, l)
	case WM_SIZE:
		// 尺寸变化时重排关键控件（坐标与 layoutMain 保持一致）
		// 注意：CreateWindowEx 期间也会触发 WM_SIZE，此时控件尚未创建完，需判空
		if hwndGrid != 0 && hwndLv != 0 && hwndProg != 0 {
			cw, ch := getClientRect(hwnd)
			leftW := gridPrefWidth()
			rightX := leftW + 12
			// 顶部控制区高约 120px（10+36+26+24+24），网格/列表从 y=120 开始
			bodyTop := int32(120)
			gridH := ch - bodyTop - 34
			moveWindow(hwndGrid, 12, bodyTop, leftW, gridH)
			moveWindow(hwndLv, rightX, bodyTop, cw-rightX-12, gridH)
			moveWindow(hwndProg, 12, 72, cw-24, 14)
			moveWindow(hwndCount, 12, ch-24, 120, 20)
			moveWindow(hwndSel, 140, ch-24, cw-160, 20)
			// 列表列宽自适应
			lvW := cw - rightX - 12
			listViewSetColumnWidth(hwndLv, 0, int(lvW*25/100))
			listViewSetColumnWidth(hwndLv, 1, int(lvW*15/100))
			listViewSetColumnWidth(hwndLv, 2, int(lvW*58/100))
		}
		return 0
	case WM_GETMINMAXINFO:
		// 限制窗口最小尺寸：保证网格最多缩到 gridMinCell 也不会裁掉末行、
		// 右侧列表仍可读（避免用户把窗口拖小后网格被切掉一部分）。
		// lParam 指向系统填好的 MINMAXINFO，先取出、改一个字段、再写回。
		var mmi MINMAXINFO
		procRtlMoveMemory.Call(uintptr(unsafe.Pointer(&mmi)), l, unsafe.Sizeof(mmi))
		mmi.PtMinTrackSize = POINT{X: 900, Y: 480}
		procRtlMoveMemory.Call(l, uintptr(unsafe.Pointer(&mmi)), unsafe.Sizeof(mmi))
		return 0
	case WM_CLOSE:
		stopAll()
		procDestroyWindow.Call(hwnd)
		return 0
	case WM_DESTROY:
		procPostQuitMessage.Call(0)
		return 0
	}
	return defWindowProc(hwnd, msg, w, l)
}

func moveWindow(hwnd uintptr, x, y, w, h int32) {
	procMoveWindow.Call(hwnd, uintptr(x), uintptr(y), uintptr(w), uintptr(h), 1)
}

// refreshInfoLabel 刷新底部信息条：
// 鼠标悬停时优先显示悬停主机（前缀「悬停:」），否则显示当前选中主机。
func refreshInfoLabel() {
	if hwndSel == 0 {
		return
	}
	idx, prefix := gridSel, ""
	// 只有网格真正有数据时才显示悬停信息（否则未扫描前鼠标划过会刷出无意义的提示）
	if gridHasData && uiHoverIdx >= 1 && uiHoverIdx <= 254 {
		idx, prefix = uiHoverIdx, "悬停: "
	}
	if idx < 1 || idx > 254 {
		setWindowText(hwndSel, "未选中主机")
		return
	}
	gridMu.Lock()
	gh := gridData[idx]
	gridMu.Unlock()
	if gh.ip == "" {
		setWindowText(hwndSel, prefix+"该地址不在本次扫描范围内")
		return
	}
	setWindowText(hwndSel, prefix+gh.ip+"  "+hostInfoText(gh))
}

func hostInfoText(gh gridHost) string {
	switch gh.state {
	case stAlive, stAliveP:
		info := fmt.Sprintf("%.1fms", gh.rtt)
		if len(gh.ports) > 0 {
			info += "  端口:" + intsToStr(gh.ports)
		}
		return info
	case stDown:
		return "离线"
	default:
		return "未扫描"
	}
}

// gridSyncList 选中网格第 idx 格时，同步高亮右侧列表的对应行（同一台主机的两个视图）。
func gridSyncList(idx int) {
	if hwndLv == 0 || idx < 1 || idx > 254 {
		return
	}
	gridMu.Lock()
	ip := gridData[idx].ip
	gridMu.Unlock()
	row := -1
	if ip != "" {
		for i, v := range sortedAlive() {
			if v == ip {
				row = i
				break
			}
		}
	}
	listViewSelectRow(hwndLv, row)
}

func handleCommand(hwnd uintptr, w, l uintptr) uintptr {
	cmd := uint32(w & 0xffff)
	switch cmd {
	case ID_BTN_SCAN:
		startScan(hwnd)
		return 0
	case ID_BTN_STOP:
		stopScan()
		return 0
	}
	return defWindowProc(hwnd, WM_COMMAND, w, l)
}

// intsToStr 把端口列表拼成 "22,80,443" 形式的字符串。
func intsToStr(a []int) string {
	s := make([]string, len(a))
	for i, v := range a {
		s[i] = fmt.Sprintf("%d", v)
	}
	return strings.Join(s, ",")
}

// ---------------------------------------------------------------------------
// 扫描
// ---------------------------------------------------------------------------

func startScan(hwnd uintptr) {
	if atomic.LoadInt32(&scanRunning) == 1 {
		return
	}
	cidr := strings.TrimSpace(getWindowText(getDlgItem(hwnd, ID_EDIT_CIDR)))
	if cidr == "" {
		cidr = "192.168.1.0/24"
	}
	if !strings.Contains(cidr, "/") {
		cidr += "/24"
	}
	portsStr := getWindowText(getDlgItem(hwnd, ID_EDIT_PORTS))
	timeout := getDlgItemInt(hwnd, ID_EDIT_TIMEOUT, true)
	conc := getDlgItemInt(hwnd, ID_EDIT_CONC, true)

	ports, err := parsePortList(portsStr)
	if err != nil {
		msgBox("端口列表错误: " + err.Error())
		return
	}
	if timeout <= 0 {
		timeout = 2000
	}
	if conc <= 0 {
		conc = 100
	}

	ips, _, err := enumerateHosts(cidr)
	if err != nil {
		msgBox(err.Error())
		return
	}
	if !icmpOK {
		msgBox("提示：ICMP 探测不可用（需管理员权限），已自动降级为仅 TCP 探测。")
	}

	scanCIDR = cidr
	scanTotal = len(ips)
	atomic.StoreInt64(&aliveCount, 0)
	atomic.StoreInt64(&scanDone, 0)
	aliveMu.Lock()
	aliveList = nil
	aliveMu.Unlock()

	// 重置 UI
	resetGrid()
	gridHasData = true
	// 预填网格：所有 IP 标为"待扫描"，先展示
	gridMu.Lock()
	for i, ip := range ips {
		last := lastOctet(ip)
		if last >= 1 && last <= 254 {
			gridData[last].ip = ip.String()
			gridData[last].state = stNone
			gridData[last].ports = nil
			gridData[last].rtt = 0
		}
		_ = i
	}
	gridMu.Unlock()
	invalidateRect(hwndGrid, true)
	listViewDeleteAll(hwndLv)
	setWindowText(hwndStatus, "正在扫描 "+cidr+" ...")
	progressSetPos(hwndProg, 0)
	enableWindow(getDlgItem(hwnd, ID_BTN_SCAN), false)
	enableWindow(getDlgItem(hwnd, ID_BTN_STOP), true)

	atomic.StoreInt32(&scanRunning, 1)
	ctx, cancel := context.WithCancel(context.Background())
	scanCancel = cancel

	// 工作池扫描
	go func() {
		defer cancel()
		jobs := make(chan net.IP)
		var wg sync.WaitGroup
		timeoutDur := ms(timeout, 2000)

		for w := 0; w < conc; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for ip := range jobs {
					if ctx.Err() != nil {
						return
					}
					alive, rtt, open := quickProbeHost(ctx, ip, timeoutDur, ports, icmpOK)
					last := lastOctet(ip)
					if last >= 1 && last <= 254 {
						gridMu.Lock()
						if alive {
							gridData[last].state = stAlive
							if len(open) > 0 {
								gridData[last].state = stAliveP
							}
							gridData[last].ports = open
							gridData[last].rtt = rttMillis(rtt)
						} else {
							gridData[last].state = stDown
						}
						gridMu.Unlock()
						if alive {
							atomic.AddInt64(&aliveCount, 1)
							aliveMu.Lock()
							aliveList = append(aliveList, ip.String())
							aliveMu.Unlock()
							// 新增存活：刷新网格 + 存活列表
							postMessage(hwnd, WM_SCAN_HOST, 0, 0)
						}
					}
					// 节流进度：每完成 8 个或全部完成才发一次进度消息，避免消息洪水卡死 UI
					n := atomic.AddInt64(&scanDone, 1)
					if n%8 == 0 || n == int64(scanTotal) {
						postMessage(hwnd, WM_SCAN_PROGRESS, 0, 0)
					}
				}
			}()
		}

		go func() {
			defer close(jobs)
			for _, ip := range ips {
				select {
				case jobs <- ip:
				case <-ctx.Done():
					return
				}
			}
		}()

		wg.Wait()
		atomic.StoreInt32(&scanRunning, 0)
		postMessage(hwnd, WM_SCAN_DONE, 0, 0)
	}()
}

func stopScan() {
	if scanCancel != nil {
		scanCancel()
	}
}

func stopAll() {
	if scanCancel != nil {
		scanCancel()
	}
	if pingCancel != nil {
		pingCancel()
	}
	if portCancel != nil {
		portCancel()
	}
}

func lastOctet(ip net.IP) int {
	ip4 := ip.To4()
	if ip4 == nil {
		return -1
	}
	return int(ip4[3])
}

func updateScanProgress() {
	total := scanTotal
	done := atomic.LoadInt64(&scanDone)
	alive := atomic.LoadInt64(&aliveCount)
	if total > 0 {
		pct := int(done) * 100 / total
		progressSetPos(hwndProg, pct)
		setWindowText(hwndStatus, fmt.Sprintf("正在扫描 %s  [已扫描 %d/%d]  存活: %d", scanCIDR, done, total, alive))
	}
	setWindowText(hwndCount, fmt.Sprintf("存活: %d", alive))
	// 网格重绘（进度变化时仅重绘网格，不重建列表）
	invalidateRect(hwndGrid, false)
}

// sortedAlive 返回按 IP 排序后的存活主机列表（列表控件展示顺序的唯一来源）。
func sortedAlive() []string {
	aliveMu.Lock()
	list := make([]string, len(aliveList))
	copy(list, aliveList)
	aliveMu.Unlock()
	sort.Strings(list)
	return list
}

func refreshHostList() {
	list := sortedAlive()

	listViewDeleteAll(hwndLv)
	for i, ip := range list {
		gridMu.Lock()
		gh := gridData[lastOctet(net.ParseIP(ip))]
		gridMu.Unlock()
		listViewInsertRow(hwndLv, i, ip, 0)
		listViewSetCell(hwndLv, i, 1, fmt.Sprintf("%.1f", gh.rtt))
		listViewSetCell(hwndLv, i, 2, intsToStr(gh.ports))
	}
	// 列表重建后按当前选中项恢复联动高亮
	if gridSel >= 1 && gridSel <= 254 {
		gridSyncList(gridSel)
	}
}

func finishScan() {
	atomic.StoreInt32(&scanRunning, 0)
	alive := atomic.LoadInt64(&aliveCount)
	setWindowText(hwndStatus, fmt.Sprintf("扫描完成：共 %d 个地址，存活 %d 个。", scanTotal, alive))
	setWindowText(hwndCount, fmt.Sprintf("存活: %d", alive))
	progressSetPos(hwndProg, 100)
	enableWindow(getDlgItem(hwndMain, ID_BTN_SCAN), true)
	enableWindow(getDlgItem(hwndMain, ID_BTN_STOP), false)
	invalidateRect(hwndGrid, false)
	refreshHostList()
}

// ---------------------------------------------------------------------------
// 右键菜单
// ---------------------------------------------------------------------------

func showContextMenu(parent uintptr, gh gridHost) {
	if gh.ip == "" {
		return
	}
	menuIP = gh.ip
	showMenuAtCursor(parent)
}

func showMenuAtCursor(parent uintptr) {
	menu, _, _ := procCreatePopupMenu.Call()
	procAppendMenuW.Call(menu, MF_STRING, ID_MENU_PING, uintptr(unsafe.Pointer(utf16Ptr("Ping 测试..."))))
	procAppendMenuW.Call(menu, MF_STRING, ID_MENU_PORT, uintptr(unsafe.Pointer(utf16Ptr("端口扫描..."))))
	procAppendMenuW.Call(menu, MF_SEPARATOR, 0, 0)
	procAppendMenuW.Call(menu, MF_STRING, ID_MENU_COPY, uintptr(unsafe.Pointer(utf16Ptr("复制 IP 地址"))))

	var pt POINT
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))

	cmd, _, _ := procTrackPopupMenu.Call(menu, TPM_RIGHTBUTTON|TPM_RETURNCMD|TPM_NONOTIFY, uintptr(pt.X), uintptr(pt.Y), 0, parent, 0)
	procDestroyMenu.Call(menu)

	switch cmd {
	case ID_MENU_PING:
		openPingDialog(menuIP)
	case ID_MENU_PORT:
		openPortDialog(menuIP)
	case ID_MENU_COPY:
		copyToClipboard(menuIP)
	}
}

// 剪贴板
func copyToClipboard(s string) {
	// 使用 CF_UNICODETEXT
	hMem, _, _ := kernel32.NewProc("GlobalAlloc").Call(0x0042 /*GHND*/, uintptr((len(s)+1)*2))
	if hMem == 0 {
		return
	}
	p, _, _ := kernel32.NewProc("GlobalLock").Call(hMem)
	utf := utf16Ptr(s)
	n := lstrlenW(utf) + 1 // 含结尾 0
	dst := unsafe.Slice((*uint16)(unsafe.Pointer(p)), n)
	src := unsafe.Slice(utf, n)
	copy(dst, src)
	kernel32.NewProc("GlobalUnlock").Call(hMem)
	user32.NewProc("OpenClipboard").Call(0)
	user32.NewProc("EmptyClipboard").Call()
	user32.NewProc("SetClipboardData").Call(13 /*CF_UNICODETEXT*/, hMem)
	user32.NewProc("CloseClipboard").Call()
}

// ---------------------------------------------------------------------------
// 消息循环
// ---------------------------------------------------------------------------

func messageLoop() {
	var m MSG
	for {
		r, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) == 0 || int32(r) == -1 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&m)))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// msgBox 简单消息框。
func msgBox(text string) {
	user32.NewProc("MessageBoxW").Call(0, uintptr(unsafe.Pointer(utf16Ptr(text))), uintptr(unsafe.Pointer(utf16Ptr("提示"))), 0)
}
