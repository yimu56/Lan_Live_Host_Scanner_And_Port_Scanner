package main

// 网格自绘控件：16×16 展示 1..254 主机的存活状态。
//
// 几何一致性（本次修复的核心）：格子的绘制位置、鼠标命中判定、悬停/选中描边
// 全部由 gridLayout 统一计算，保证"光标在哪一格"与"哪一格被高亮/选中"永远一致。
//
// 历史缺陷：绘制端格子编号 idx = row*16+col+1（1 起），而命中端返回 row*16+col（0 起），
// 两套编号相差 1，于是高亮/选中整体向左偏移一格；每行第 1 格还会算出 0 而被过滤掉，
// 表现为整列无响应。

import (
	"sync"
	"syscall"
	"unsafe"
)

const (
	gridClassName = "HostGridCtrl"

	gridCols = 16
	gridRows = 16 // 16*16 = 256 个格子，但只用 1..254

	gridHostMin = 1
	gridHostMax = 254 // 255 是广播地址、256 越界，这两个格子保持空白且不响应鼠标

	gridCellDesign = 30 // 设计格子边长（像素）
	gridGapDesign  = 4  // 设计格子间距
	gridPitchMax   = 44 // 自适应放大上限（cell+gap）
	gridMinCell    = 12 // 自适应缩小下限
	gridMargin     = 4  // 内容与控件边缘的最小留白

	tmeLeave = 0x00000002 // TrackMouseEvent: 离开客户区时通知
)

// cellState 单个格子的状态。
const (
	stNone   = 0 // 未扫描
	stDown   = 1 // 离线
	stAlive  = 2 // 存活
	stAliveP = 3 // 存活+端口
)

// gridHost 每台主机的展示信息。
type gridHost struct {
	ip    string
	state int
	ports []int
	rtt   float64
}

// ---------------------------------------------------------------------------
// 几何：绘制与命中判定的唯一来源
// ---------------------------------------------------------------------------

type gridLayout struct {
	cell    int32 // 格子边长
	gap     int32 // 格子间距
	originX int32 // 内容区左上角（客户区坐标）
	originY int32
	cols    int
	rows    int
}

func (l gridLayout) pitch() int32 { return l.cell + l.gap }

// rectOf 返回第 idx 格（1 起，与 IP 末位一一对应）的客户区矩形。
func (l gridLayout) rectOf(idx int) RECT {
	if idx < 1 || idx > l.cols*l.rows {
		return RECT{}
	}
	col := (idx - 1) % l.cols
	row := (idx - 1) / l.cols
	x := l.originX + int32(col)*l.pitch() + l.gap
	y := l.originY + int32(row)*l.pitch() + l.gap
	return RECT{x, y, x + l.cell, y + l.cell}
}

// hitTest 把客户区坐标映射为格子编号（1 起）。返回 -1 表示不在任何格子上。
//
// 判定把坐标吸附到最近的格子中心：鼠标落在 4px 间隙上时仍会命中相邻格子，
// 不再出现"格与格之间高亮闪断"的空洞区，选择精度与手感都更好。
func (l gridLayout) hitTest(x, y int32) int {
	col := snapIndex(x-l.originX, l.gap, l.cell, l.pitch())
	row := snapIndex(y-l.originY, l.gap, l.cell, l.pitch())
	if col < 0 || col >= int32(l.cols) || row < 0 || row >= int32(l.rows) {
		return -1
	}
	// 与绘制端完全相同的编号公式，二者不可再分头演算。
	idx := int(row)*l.cols + int(col) + 1
	if idx < gridHostMin || idx > gridHostMax {
		return -1 // 末尾两个空格子不参与交互
	}
	return idx
}

func snapIndex(d, gap, cell, pitch int32) int32 {
	center := gap + cell/2 // 第 0 格中心相对内容原点的偏移
	return floorDiv(d-center+pitch/2, pitch)
}

func floorDiv(a, b int32) int32 {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

// computeGridLayout 按客户区尺寸求自适应布局：
// 优先使用设计尺寸，空间不足时等比缩小（保证 16 行完整可见），
// 空间充裕时适度放大但不超过 gridPitchMax，并整体居中。
func computeGridLayout(w, h int32) gridLayout {
	l := gridLayout{cell: gridCellDesign, gap: gridGapDesign, cols: gridCols, rows: gridRows}
	availW := w - gridMargin*2
	availH := h - gridMargin*2
	if availW < int32(gridCols) || availH < int32(gridRows) {
		return l // 尺寸异常偏小时保留最小结构，由窗口最小尺寸限制兜底
	}
	pitch := availW / int32(gridCols)
	if p := availH / int32(gridRows); p < pitch {
		pitch = p
	}
	if pitch > gridPitchMax {
		pitch = gridPitchMax
	}
	gap := int32(gridGapDesign)
	if cell := pitch - gap; cell < gridMinCell {
		gap = 1 // 空间紧张时优先保格子、让间隙
	}
	cell := pitch - gap
	if cell < 1 {
		cell, gap = 1, 0
	}
	l.cell, l.gap = cell, gap

	contentW, contentH := int32(l.cols)*pitch, int32(l.rows)*pitch
	l.originX = (w - contentW) / 2
	l.originY = (h - contentH) / 2
	if l.originX < 0 {
		l.originX = 0
	}
	if l.originY < 0 {
		l.originY = 0
	}
	return l
}

// gridPrefWidth 返回网格控件在"设计尺寸"下需要的窗口宽度（含 2px 客户区边框）。
func gridPrefWidth() int32 {
	return int32(gridCols)*(gridCellDesign+gridGapDesign) + gridMargin*2 + 4
}

// ---------------------------------------------------------------------------
// 状态
// ---------------------------------------------------------------------------

var (
	gridData               = [256]gridHost{}
	gridSel                = -1
	gridHover              = -1
	gridHasData            = false
	gridFont, gridFontBold uintptr
	gridFontPx             int32
	gridMu                 sync.Mutex // 保护 gridData 的并发读写（扫描协程写 / UI 线程读）
	gridLay                = gridLayout{cell: gridCellDesign, gap: gridGapDesign, cols: gridCols, rows: gridRows}
	gridTrackingLeave      bool
)

// ---------------------------------------------------------------------------
// 窗口过程
// ---------------------------------------------------------------------------

func gridWndProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case WM_ERASEBKGND:
		return 1 // 自绘 + 双缓冲，无需系统擦背景
	case WM_PRINTCLIENT:
		// 支持把自身画到任意 DC（截图工具 / 打印 / DWM 合成兜底路径）
		cw, ch := getClientRect(hwnd)
		paintGridContent(uintptr(w), cw, ch)
		return 0
	case WM_PAINT:
		var ps PAINTSTRUCT
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		paintGrid(hwnd, hdc)
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_LBUTTONDOWN:
		if idx := gridLay.hitTest(lxy(l)); idx >= 1 {
			setGridSelection(hwnd, idx)
		}
		return 0
	case WM_LBUTTONDBLCLK:
		// 双击直接对该主机做 Ping 测试（与右键菜单同一入口）
		if idx := gridLay.hitTest(lxy(l)); idx >= 1 {
			setGridSelection(hwnd, idx)
			gridMu.Lock()
			gh := gridData[idx]
			gridMu.Unlock()
			if gh.ip != "" {
				postMessage(getParent(hwnd), WM_GRID_DBLCLK, uintptr(idx), 0)
			}
		}
		return 0
	case WM_RBUTTONUP:
		if idx := gridLay.hitTest(lxy(l)); idx >= 1 {
			setGridSelection(hwnd, idx)
			postMessage(getParent(hwnd), WM_APP+2, uintptr(idx), 0)
		}
		return 0
	case WM_MOUSEMOVE:
		x, y := lxy(l)
		if !gridTrackingLeave {
			trackMouseLeave(hwnd)
		}
		if idx := gridLay.hitTest(x, y); idx != gridHover {
			gridHover = idx
			invalidateRect(hwnd, false)
			postMessage(getParent(hwnd), WM_GRID_HOVER, uintptr(idx), 0)
		}
		return 0
	case WM_MOUSELEAVE:
		// 关键：没有这条消息，鼠标移出控件后高亮会"粘"在最后一格上。
		gridTrackingLeave = false
		if gridHover != -1 {
			gridHover = -1
			invalidateRect(hwnd, false)
			postMessage(getParent(hwnd), WM_GRID_HOVER, ^uintptr(0), 0)
		}
		return 0
	case WM_SETCURSOR:
		if gridLay.hitTest(gridHitTestAtCursor(hwnd)) >= 1 {
			c, _, _ := procLoadCursorW.Call(0, IDC_HAND)
			procSetCursor.Call(c)
			return 1
		}
		return defWindowProc(hwnd, msg, w, l)
	case WM_SIZE:
		cw, ch := getClientRect(hwnd)
		gridLay = computeGridLayout(cw, ch)
		invalidateRect(hwnd, true)
		return 0
	}
	return defWindowProc(hwnd, msg, w, l)
}

// setGridSelection 统一处理选中：更新高亮、重绘、并通知主窗口（刷新信息条 + 联动右侧列表）。
func setGridSelection(hwnd uintptr, idx int) {
	if gridSel == idx {
		return
	}
	gridSel = idx
	invalidateRect(hwnd, false)
	postMessage(getParent(hwnd), WM_GRID_SEL, uintptr(idx), 0)
}

func getParent(hwnd uintptr) uintptr {
	r, _, _ := procGetParent.Call(hwnd)
	return r
}

// lxy 从鼠标消息的 lParam 取出客户区坐标（含符号扩展，适配负坐标）。
func lxy(l uintptr) (int32, int32) {
	return int32(int16(l & 0xffff)), int32(int16((l >> 16) & 0xffff))
}

func trackMouseLeave(hwnd uintptr) {
	var tme struct {
		Size    uint32
		Flags   uint32
		Hwnd    uintptr
		Timeout uint32
	}
	tme.Size = uint32(unsafe.Sizeof(tme))
	tme.Flags = tmeLeave
	tme.Hwnd = hwnd
	procTrackMouseEvent.Call(uintptr(unsafe.Pointer(&tme)))
	gridTrackingLeave = true
}

func gridHitTestAtCursor(hwnd uintptr) (int32, int32) {
	var pt POINT
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	return pt.X, pt.Y
}

// ---------------------------------------------------------------------------
// 绘制
// ---------------------------------------------------------------------------

func paintGrid(hwnd, hdc uintptr) {
	w, h := getClientRect(hwnd)
	if gridLay.cols == 0 {
		gridLay = computeGridLayout(w, h)
	}
	// 双缓冲：悬停高亮时逐格重绘不再闪烁
	memDC, memBmp, oldBmp := createDoubleBuffer(hdc, w, h)
	target := hdc
	if memDC != 0 {
		target = memDC
	}
	paintGridContent(target, w, h)
	if memDC != 0 {
		bitBlt(hdc, memDC, w, h)
		destroyDoubleBuffer(memDC, memBmp, oldBmp)
	}
}

func paintGridContent(hdc uintptr, w, h int32) {
	fillRect(hdc, RECT{0, 0, w, h}, brush(cBG))

	if !gridHasData {
		drawTextCentered(hdc, RECT{0, 0, w, h}, "请先点击「开始扫描」", cMuted)
		return
	}

	// 字号随格子尺寸走，避免大格子里的小字或小格子里的糊字
	ensureGridFonts(gridLay.cell)

	// 拷贝快照，避免自绘过程中与扫描协程竞争 gridData
	gridMu.Lock()
	snapshot := gridData
	gridMu.Unlock()

	for idx := gridHostMin; idx <= gridHostMax; idx++ {
		r := gridLay.rectOf(idx)
		if r.Right <= 0 || r.Right > w || r.Bottom > h {
			continue // 尺寸突变期间的越界格子跳过，避免画出界
		}
		gh := snapshot[idx]

		var cellCol color
		switch gh.state {
		case stAlive:
			cellCol = cAlive
		case stAliveP:
			cellCol = cAliveP
		case stDown:
			cellCol = cCellDown
		default:
			cellCol = cCellNone
		}
		fillRect(hdc, r, brush(cellCol))
		strokeRect(hdc, r, brush(cHeader), 1) // 1px 底色描边

		// 悬停：格子内侧 1px 浅色描边（选中格不再叠加，避免两种框互相干扰）
		if idx == gridHover && idx != gridSel {
			strokeRect(hdc, r, brush(cHover), 1)
		}

		// 数字
		txtCol := cText
		if gh.state == stAlive || gh.state == stAliveP {
			txtCol = color{0x06, 0x28, 0x1a} // 绿底压深色字，对比度更高
			procSelectObject.Call(hdc, gridFontBold)
		} else {
			procSelectObject.Call(hdc, gridFont)
		}
		drawTextCentered(hdc, r, itoa(idx), txtCol)

		// 存活+端口：右上角小方点标记
		if gh.state == stAliveP && len(gh.ports) > 0 {
			d := gridLay.cell / 6
			if d < 2 {
				d = 2
			}
			fillRect(hdc, RECT{r.Right - d - 3, r.Top + 3, r.Right - 3, r.Top + d + 3}, brush(color{0x06, 0x28, 0x1a}))
		}

		// 选中：2px 强调色外框，比悬停的浅色内框更醒目
		if idx == gridSel {
			strokeRect(hdc, inflateRect(r, 1), brush(cAccent), 2)
		}
	}
}

// ensureGridFonts 按格子尺寸创建/复用字体（尺寸不变就不重建，避免 GDI 对象泄漏）。
func ensureGridFonts(cell int32) {
	px := cell * 42 / 100
	if px < 10 {
		px = 10
	}
	if px > 18 {
		px = 18
	}
	if gridFont != 0 && gridFontPx == px {
		return
	}
	gridFont = createFont(int(px), false, "Segoe UI")
	gridFontBold = createFont(int(px), true, "Segoe UI")
	gridFontPx = px
}

// resetGrid 清空网格数据。
func resetGrid() {
	gridMu.Lock()
	gridData = [256]gridHost{}
	gridSel = -1
	gridHover = -1
	gridHasData = false
	gridMu.Unlock()
}

// registerGridClass 注册网格窗口类。
func registerGridClass(hInst uintptr) {
	var wc WNDCLASSEXW
	wc.CbSize = uint32(unsafe.Sizeof(wc))
	wc.LpfnWndProc = syscall.NewCallback(gridWndProc)
	wc.HInstance = hInst
	wc.Style = CS_DBLCLKS // 双击 Ping 需要
	wc.HCursor, _, _ = procLoadCursorW.Call(0, IDC_ARROW)
	wc.HbrBackground = 0
	wc.LpszClassName = utf16Ptr(gridClassName)
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	buf := [8]byte{}
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}
