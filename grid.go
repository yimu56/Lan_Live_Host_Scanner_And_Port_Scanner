package main

// 网格自绘控件：16×16 展示 1-254 主机的存活状态。
// 自定义窗口类 + WM_PAINT 自绘，支持悬停高亮、左键选中、右键菜单。

import (
	"sync"
	"syscall"
	"unsafe"
)

const (
	gridClassName = "HostGridCtrl"
	gridCell      = 30 // 格子边长（像素）
	gridGap       = 4  // 格子间距
	gridCols      = 16
	gridRows      = 16 // 16*16=256，实际只用 1-254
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

// 网格全局数据（由主窗口持有，这里用包级变量以便 WndProc 访问）。
var (
	gridData               = [256]gridHost{}
	gridSel                = -1
	gridHover              = -1
	gridHasData            = false
	gridFont, gridFontBold uintptr
	gridMu                 sync.Mutex // 保护 gridData 的并发读写（扫描协程写 / UI 线程读）
)

func gridWndProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	switch msg {
	case WM_ERASEBKGND:
		return 1 // 自绘，避免闪烁
	case WM_PAINT:
		var ps PAINTSTRUCT
		hdc, _, _ := procBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		paintGrid(hwnd, hdc)
		procEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
		return 0
	case WM_LBUTTONDOWN:
		idx := gridHitTest(l)
		if idx >= 1 && idx <= 254 {
			gridSel = idx
			invalidateRect(hwnd, false)
			// 通知主窗口选中变化
			postMessage(getParent(hwnd), WM_APP+1, uintptr(idx), 0)
		}
		return 0
	case WM_RBUTTONUP:
		idx := gridHitTest(l)
		if idx >= 1 && idx <= 254 {
			gridSel = idx
			invalidateRect(hwnd, false)
			postMessage(getParent(hwnd), WM_APP+2, uintptr(idx), 0)
		}
		return 0
	case WM_MOUSEMOVE:
		idx := gridHitTest(l)
		if idx != gridHover {
			gridHover = idx
			invalidateRect(hwnd, false)
		}
		return 0
	case WM_SETCURSOR:
		if gridHitTestAtCursor(hwnd) >= 1 {
			c, _, _ := procLoadCursorW.Call(0, IDC_HAND)
			procSetCursor.Call(c)
			return 1
		}
		return defWindowProc(hwnd, msg, w, l)
	case WM_SIZE:
		invalidateRect(hwnd, true)
		return 0
	}
	return defWindowProc(hwnd, msg, w, l)
}

func getParent(hwnd uintptr) uintptr {
	r, _, _ := procGetParent.Call(hwnd)
	return r
}

func gridHitTest(l uintptr) int {
	x := int(int16(l & 0xffff))
	y := int(int16((l >> 16) & 0xffff))
	col := x / (gridCell + gridGap)
	row := y / (gridCell + gridGap)
	// 检查是否落在格子内部（而非间隙）
	lx := col*(gridCell+gridGap) + gridGap
	ly := row*(gridCell+gridGap) + gridGap
	if x >= lx && x < lx+gridCell && y >= ly && y < ly+gridCell {
		if col >= 0 && col < gridCols && row >= 0 && row < gridRows {
			return row*gridCols + col
		}
	}
	return -1
}

func gridHitTestAtCursor(hwnd uintptr) int {
	var pt POINT
	procGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	procScreenToClient.Call(hwnd, uintptr(unsafe.Pointer(&pt)))
	l := uintptr(uint32(uint16(pt.X)) | uint32(uint16(pt.Y))<<16)
	return gridHitTest(l)
}

func paintGrid(hwnd uintptr, hdc uintptr) {
	w, h := getClientRect(hwnd)

	// 背景
	bg := makeBrush(cBG)
	var r RECT
	r.Right, r.Bottom = w, h
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), bg)
	procDeleteObject.Call(bg)

	if !gridHasData {
		drawTextCentered(hdc, RECT{0, 0, w, h}, "请先点击「开始扫描」", cMuted)
		return
	}

	// 默认字体（若未设置）
	if gridFont == 0 {
		gridFont = createFont(12, false, "Segoe UI")
		gridFontBold = createFont(12, true, "Segoe UI")
	}

	procSelectObject.Call(hdc, gridFont)

	// 拷贝网格快照，避免自绘过程中与扫描协程竞争 gridData
	gridMu.Lock()
	snapshot := gridData
	gridMu.Unlock()

	for idx := 1; idx <= 254; idx++ {
		col := (idx - 1) % gridCols
		row := (idx - 1) / gridCols
		x := int32(col*(gridCell+gridGap) + gridGap)
		y := int32(row*(gridCell+gridGap) + gridGap)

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

		br := makeBrush(cellCol)
		cr := RECT{x, y, x + gridCell, y + gridCell}
		procFillRect.Call(hdc, uintptr(unsafe.Pointer(&cr)), br)
		procDeleteObject.Call(br)

		// 边框
		brd := makeBrush(cHeader)
		top := RECT{x, y, x + gridCell, y + 1}
		bot := RECT{x, y + gridCell - 1, x + gridCell, y + gridCell}
		lft := RECT{x, y, x + 1, y + gridCell}
		rgt := RECT{x + gridCell - 1, y, x + gridCell, y + gridCell}
		procFillRect.Call(hdc, uintptr(unsafe.Pointer(&top)), brd)
		procFillRect.Call(hdc, uintptr(unsafe.Pointer(&bot)), brd)
		procFillRect.Call(hdc, uintptr(unsafe.Pointer(&lft)), brd)
		procFillRect.Call(hdc, uintptr(unsafe.Pointer(&rgt)), brd)
		procDeleteObject.Call(brd)

		// 悬停高亮
		if idx == gridHover && gridHover >= 1 {
			hl := makeBrush(color{0x3a, 0x4a, 0x6a})
			hlr := RECT{x, y, x + gridCell, y + gridCell}
			// 用半透明效果替代：画一层浅色边框
			procDeleteObject.Call(hl)
			// 悬停描边
			ob := makeBrush(cAccent)
			ot := RECT{x, y, x + gridCell, y + 2}
			ob2 := RECT{x, y + gridCell - 2, x + gridCell, y + gridCell}
			ol := RECT{x, y, x + 2, y + gridCell}
			or := RECT{x + gridCell - 2, y, x + gridCell, y + gridCell}
			procFillRect.Call(hdc, uintptr(unsafe.Pointer(&ot)), ob)
			procFillRect.Call(hdc, uintptr(unsafe.Pointer(&ob2)), ob)
			procFillRect.Call(hdc, uintptr(unsafe.Pointer(&ol)), ob)
			procFillRect.Call(hdc, uintptr(unsafe.Pointer(&or)), ob)
			procDeleteObject.Call(ob)
			_ = hlr
		}

		// 选中描边
		if idx == gridSel {
			ob := makeBrush(cAccent)
			ot := RECT{x - 1, y - 1, x + gridCell + 1, y + 1}
			ob2 := RECT{x - 1, y + gridCell - 1, x + gridCell + 1, y + gridCell + 1}
			ol := RECT{x - 1, y - 1, x + 1, y + gridCell + 1}
			or := RECT{x + gridCell - 1, y - 1, x + gridCell + 1, y + gridCell + 1}
			procFillRect.Call(hdc, uintptr(unsafe.Pointer(&ot)), ob)
			procFillRect.Call(hdc, uintptr(unsafe.Pointer(&ob2)), ob)
			procFillRect.Call(hdc, uintptr(unsafe.Pointer(&ol)), ob)
			procFillRect.Call(hdc, uintptr(unsafe.Pointer(&or)), ob)
			procDeleteObject.Call(ob)
		}

		// 数字
		txtCol := cText
		if gh.state == stAliveP {
			txtCol = color{0x06, 0x28, 0x1a} // 深色底上浅字
		} else if gh.state == stAlive {
			txtCol = color{0x06, 0x28, 0x1a}
		}
		if gh.state == stAlive || gh.state == stAliveP {
			procSelectObject.Call(hdc, gridFontBold)
		} else {
			procSelectObject.Call(hdc, gridFont)
		}
		numStr := itoa(idx)
		drawTextCentered(hdc, RECT{x, y, x + gridCell, y + gridCell}, numStr, txtCol)

		// 存活+端口：右上角小圆点标记
		if gh.state == stAliveP && len(gh.ports) > 0 {
			dot := makeBrush(color{0x06, 0x28, 0x1a})
			dr := RECT{x + gridCell - 6, y + 2, x + gridCell - 2, y + 6}
			procFillRect.Call(hdc, uintptr(unsafe.Pointer(&dr)), dot)
			procDeleteObject.Call(dot)
		}
	}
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
	wc.HCursor, _, _ = procLoadCursorW.Call(0, IDC_ARROW)
	wc.HbrBackground = 0
	wc.LpszClassName = utf16Ptr(gridClassName)
	procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
}
