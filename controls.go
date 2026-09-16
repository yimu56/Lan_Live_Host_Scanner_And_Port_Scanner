package main

// 控件创建与自绘辅助：创建各类子控件、字体、颜色、文本绘制、网格单元格自绘。

import (
	"unsafe"
)

// ---------------------------------------------------------------------------
// 字体
// ---------------------------------------------------------------------------

func createFont(pxHeight int, bold bool, face string) uintptr {
	weight := FW_NORMAL
	if bold {
		weight = FW_SEMIBOLD
	}
	h, _, _ := procCreateFontW.Call(
		uintptr(int32(-pxHeight)), // 负值=以像素为单位
		0, 0, 0,
		uintptr(weight),
		0, 0, 0,
		DEFAULT_CHARSET,
		0, 0,
		CLEARTYPE_QUALITY,
		0,
		uintptr(unsafe.Pointer(utf16Ptr(face))),
	)
	return h
}

func setFont(hwnd uintptr, font uintptr) {
	procSendMessageW.Call(hwnd, WM_SETFONT, font, 1)
}

// ---------------------------------------------------------------------------
// 颜色
// ---------------------------------------------------------------------------

type color struct{ r, g, b uint8 }

func rgb(r, g, b uint8) uint32 {
	return uint32(r) | uint32(g)<<8 | uint32(b)<<16
}

func COLORREF(c color) uint32 {
	return rgb(c.r, c.g, c.b)
}

// 主题色板（深色）
var (
	cBG       = color{0x14, 0x18, 0x24} // 主背景
	cPanel    = color{0x1d, 0x24, 0x33} // 面板
	cCellBG   = color{0x23, 0x2c, 0x40} // 网格底
	cCellDown = color{0x3a, 0x43, 0x56} // 离线
	cCellNone = color{0x23, 0x2c, 0x40} // 未扫描
	cAlive    = color{0x1f, 0xb4, 0x6a} // 存活绿
	cAliveP   = color{0x35, 0xd9, 0x87} // 存活+端口亮绿
	cAccent   = color{0x4f, 0x8c, 0xff} // 蓝色强调
	cText     = color{0xdb, 0xe4, 0xf4} // 主文字
	cMuted    = color{0x8f, 0xa0, 0xbf} // 弱文字
	cRed      = color{0xff, 0x5d, 0x5d} // 红色
	cAmber    = color{0xff, 0xb0, 0x20} // 琥珀
	cHeader   = color{0x2a, 0x35, 0x50} // 标题栏/边框
	cSel      = color{0x25, 0x31, 0x54} // 选中
	cHover    = color{0x9f, 0xb0, 0xcc} // 悬停描边（浅灰蓝，与选中的强调蓝区分开）

	colorBG    = COLORREF(cBG)
	colorPanel = COLORREF(cPanel)
	colorText  = COLORREF(cText)
	colorMuted = COLORREF(cMuted)
)

func makeBrush(c color) uintptr {
	h, _, _ := procCreateSolidBrush.Call(uintptr(COLORREF(c)))
	return h
}

// 画刷缓存：自绘网格每帧要涂 1000+ 个小矩形，逐次 CreateSolidBrush/DeleteObject
// 会产生大量 GDI 调用（悬停重绘时明显卡顿）。这里按颜色缓存复用，不再释放。
var brushCache = map[uint32]uintptr{}

func brush(c color) uintptr {
	key := COLORREF(c)
	if h, ok := brushCache[key]; ok {
		return h
	}
	h, _, _ := procCreateSolidBrush.Call(uintptr(key))
	brushCache[key] = h
	return h
}

// ---------------------------------------------------------------------------
// 矩形绘制 / 双缓冲
// ---------------------------------------------------------------------------

func fillRect(hdc uintptr, r RECT, br uintptr) {
	procFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), br)
}

// strokeRect 沿矩形边框涂 t 像素粗的实线。
func strokeRect(hdc uintptr, r RECT, br uintptr, t int32) {
	if t < 1 {
		t = 1
	}
	fillRect(hdc, RECT{r.Left, r.Top, r.Right, r.Top + t}, br)
	fillRect(hdc, RECT{r.Left, r.Bottom - t, r.Right, r.Bottom}, br)
	fillRect(hdc, RECT{r.Left, r.Top + t, r.Left + t, r.Bottom - t}, br)
	fillRect(hdc, RECT{r.Right - t, r.Top + t, r.Right, r.Bottom - t}, br)
}

func inflateRect(r RECT, d int32) RECT {
	return RECT{r.Left - d, r.Top - d, r.Right + d, r.Bottom + d}
}

// createDoubleBuffer 为 hdc 创建兼容的内存 DC 与位图，用于无闪烁绘制。
func createDoubleBuffer(hdc uintptr, w, h int32) (memDC, memBmp, oldBmp uintptr) {
	if w <= 0 || h <= 0 {
		return 0, 0, 0
	}
	memDC, _, _ = procCreateCompatibleDC.Call(hdc)
	if memDC == 0 {
		return 0, 0, 0
	}
	memBmp, _, _ = procCreateCompatibleBitmap.Call(hdc, uintptr(w), uintptr(h))
	if memBmp == 0 {
		procDeleteDC.Call(memDC)
		return 0, 0, 0
	}
	oldBmp, _, _ = procSelectObject.Call(memDC, memBmp)
	return memDC, memBmp, oldBmp
}

func destroyDoubleBuffer(memDC, memBmp, oldBmp uintptr) {
	if memDC == 0 {
		return
	}
	procSelectObject.Call(memDC, oldBmp)
	if memBmp != 0 {
		procDeleteObject.Call(memBmp)
	}
	procDeleteDC.Call(memDC)
}

func bitBlt(dst, src uintptr, w, h int32) {
	procBitBlt.Call(dst, 0, 0, uintptr(w), uintptr(h), src, 0, 0, SRCCOPY)
}

// ---------------------------------------------------------------------------
// 文本绘制
// ---------------------------------------------------------------------------

func drawText(hdc uintptr, x, y int32, text string, col color) {
	procSetTextColor.Call(hdc, uintptr(COLORREF(col)))
	procSetBkMode.Call(hdc, TRANSPARENT)
	p := utf16Ptr(text)
	procTextOutW.Call(hdc, uintptr(x), uintptr(y), uintptr(unsafe.Pointer(p)), uintptr(lstrlenW(p)))
}

func drawTextCentered(hdc uintptr, r RECT, text string, col color) {
	procSetTextColor.Call(hdc, uintptr(COLORREF(col)))
	procSetBkMode.Call(hdc, TRANSPARENT)
	p := utf16Ptr(text)
	n := lstrlenW(p)
	var size struct{ cx, cy int32 }
	procGetTextExtentPoint32W.Call(hdc, uintptr(unsafe.Pointer(p)), uintptr(int32(n)), uintptr(unsafe.Pointer(&size)))
	w := r.Right - r.Left
	h := r.Bottom - r.Top
	x := r.Left + (w-size.cx)/2
	y := r.Top + (h-size.cy)/2
	if x < r.Left {
		x = r.Left
	}
	procTextOutW.Call(hdc, uintptr(x), uintptr(y), uintptr(unsafe.Pointer(p)), uintptr(n))
}

// ---------------------------------------------------------------------------
// 创建窗口与控件
// ---------------------------------------------------------------------------

func createWindowEx(exStyle uint32, class, title string, style uint32, x, y, w, h int32, parent uintptr, menuID int) uintptr {
	hwnd, _, _ := procCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(utf16Ptr(class))),
		uintptr(unsafe.Pointer(utf16Ptr(title))),
		uintptr(style),
		uintptr(x), uintptr(y), uintptr(w), uintptr(h),
		parent,
		uintptr(menuID),
		0, 0,
	)
	return hwnd
}

func createChild(class, text string, style uint32, x, y, w, h int32, parent uintptr, id int) uintptr {
	return createWindowEx(0, class, text, style|WS_CHILD|WS_VISIBLE, x, y, w, h, parent, id)
}

func createLabel(text string, x, y, w, h int32, parent uintptr, id int, center bool) uintptr {
	st := uint32(SS_LEFT)
	if center {
		st = SS_CENTER
	}
	return createChild(STATIC, text, st, x, y, w, h, parent, id)
}

func createEdit(text string, x, y, w, h int32, parent uintptr, id int) uintptr {
	style := uint32(WS_TABSTOP | ES_LEFT | ES_AUTOHSCROLL)
	return createWindowEx(WS_EX_CLIENTEDGE, EDIT, text, style|WS_CHILD|WS_VISIBLE, x, y, w, h, parent, id)
}

func createEditNum(text string, x, y, w, h int32, parent uintptr, id int) uintptr {
	style := uint32(WS_TABSTOP | ES_LEFT | ES_AUTOHSCROLL | ES_NUMBER)
	return createWindowEx(WS_EX_CLIENTEDGE, EDIT, text, style|WS_CHILD|WS_VISIBLE, x, y, w, h, parent, id)
}

func createEditMulti(text string, x, y, w, h int32, parent uintptr, id int, readonly bool) uintptr {
	style := uint32(WS_TABSTOP | ES_LEFT | ES_MULTILINE | ES_AUTOVSCROLL | WS_VSCROLL)
	if readonly {
		style |= ES_READONLY
	}
	return createWindowEx(WS_EX_CLIENTEDGE, EDIT, text, style|WS_CHILD|WS_VISIBLE, x, y, w, h, parent, id)
}

func createButton(text string, x, y, w, h int32, parent uintptr, id int, def bool) uintptr {
	st := uint32(BS_PUSHBUTTON | WS_TABSTOP)
	if def {
		st |= BS_DEFPUSHBUTTON
	}
	return createChild(BUTTON, text, st, x, y, w, h, parent, id)
}

func createCombo(x, y, w, h int32, parent uintptr, id int) uintptr {
	style := uint32(WS_TABSTOP | CBS_DROPDOWNLIST | WS_VSCROLL)
	return createChild(COMBOBOX, "", style, x, y, w, h, parent, id)
}

func comboAddString(hwnd uintptr, s string) {
	procSendMessageW.Call(hwnd, CB_ADDSTRING, 0, uintptr(unsafe.Pointer(utf16Ptr(s))))
}

func comboSetCurSel(hwnd uintptr, idx int) {
	procSendMessageW.Call(hwnd, CB_SETCURSEL, uintptr(idx), 0)
}

func comboGetCurSel(hwnd uintptr) int {
	r, _, _ := procSendMessageW.Call(hwnd, CB_GETCURSEL, 0, 0)
	return int(int32(r))
}

func comboReset(hwnd uintptr) {
	procSendMessageW.Call(hwnd, CB_RESETCONTENT, 0, 0)
}

func createProgress(x, y, w, h int32, parent uintptr, id int, marquee bool) uintptr {
	st := uint32(0)
	if marquee {
		st = PBS_MARQUEE
	}
	return createChild(MSCTLS_PROGRESS32, "", st, x, y, w, h, parent, id)
}

func progressSetRange(hwnd uintptr, lo, hi int) {
	procSendMessageW.Call(hwnd, PBM_SETRANGE32, uintptr(lo), uintptr(hi))
}

func progressSetPos(hwnd uintptr, pos int) {
	procSendMessageW.Call(hwnd, PBM_SETPOS, uintptr(pos), 0)
}

func progressMarquee(hwnd uintptr, on bool) {
	var v uintptr
	if on {
		v = 1
	}
	procSendMessageW.Call(hwnd, PBM_SETMARQUEE, v, 0)
}

// ---------------------------------------------------------------------------
// 列表控件（ListView）
// ---------------------------------------------------------------------------

func createListView(x, y, w, h int32, parent uintptr, id int) uintptr {
	style := uint32(LVS_REPORT | LVS_SINGLESEL | LVS_SHOWSELALWAYS)
	return createWindowEx(WS_EX_CLIENTEDGE, WC_LISTVIEW, "", style|WS_CHILD|WS_VISIBLE, x, y, w, h, parent, id)
}

func listViewSetExtendedStyle(hwnd uintptr) {
	ex := uintptr(LVS_EX_FULLROWSELECT | LVS_EX_GRIDLINES | LVS_EX_DOUBLEBUFFER)
	procSendMessageW.Call(hwnd, LVM_SETEXTENDEDLISTVIEWSTYLE, 0, ex)
}

func listViewAddColumn(hwnd uintptr, idx int, title string, width int) {
	var col LVCOLUMNW
	col.Mask = LVIF_TEXT
	col.Fmt = 0
	col.Cx = int32(width)
	col.PszText = utf16Ptr(title)
	col.ISubItem = int32(idx)
	procSendMessageW.Call(hwnd, LVM_INSERTCOLUMNW, uintptr(idx), uintptr(unsafe.Pointer(&col)))
}

func listViewSetColumnWidth(hwnd uintptr, idx, width int) {
	if hwnd == 0 {
		return
	}
	// LVM_SETCOLUMNWIDTH：wParam=列索引，lParam=像素宽度
	procSendMessageW.Call(hwnd, LVM_SETCOLUMNWIDTH, uintptr(idx), uintptr(width))
}

func listViewDeleteAll(hwnd uintptr) {
	procSendMessageW.Call(hwnd, LVM_DELETEALLITEMS, 0, 0)
}

func listViewCount(hwnd uintptr) int {
	r, _, _ := procSendMessageW.Call(hwnd, LVM_GETITEMCOUNT, 0, 0)
	return int(r)
}

func listViewInsertRow(hwnd uintptr, idx int, text string, param uintptr) int {
	var item LVITEMW
	item.Mask = LVIF_TEXT | LVIF_PARAM
	item.IItem = int32(idx)
	item.PszText = utf16Ptr(text)
	item.LParam = param
	r, _, _ := procSendMessageW.Call(hwnd, LVM_INSERTITEMW, 0, uintptr(unsafe.Pointer(&item)))
	return int(r)
}

func listViewSetCell(hwnd uintptr, row, col int, text string) {
	var item LVITEMW
	item.Mask = LVIF_TEXT
	item.IItem = int32(row)
	item.ISubItem = int32(col)
	item.PszText = utf16Ptr(text)
	procSendMessageW.Call(hwnd, LVM_SETITEMTEXTW, uintptr(row), uintptr(unsafe.Pointer(&item)))
}

func listViewGetParam(hwnd uintptr, row int) uintptr {
	var item LVITEMW
	item.Mask = LVIF_PARAM
	item.IItem = int32(row)
	procSendMessageW.Call(hwnd, LVM_GETITEMTEXTW, uintptr(row), uintptr(unsafe.Pointer(&item)))
	return item.LParam
}

func listViewGetSelected(hwnd uintptr) int {
	// 从 -1 开始找第一个选中项
	r, _, _ := procSendMessageW.Call(hwnd, LVM_GETNEXTITEM, ^uintptr(0), LVIS_SELECTED)
	return int(int32(r))
}

// listViewSelectRow 选中并聚焦指定行（-1 表示清空选中），必要时滚动到可见。
func listViewSelectRow(hwnd uintptr, row int) {
	if hwnd == 0 {
		return
	}
	// 先清掉所有选中项
	n := listViewCount(hwnd)
	var item LVITEMW
	item.Mask = LVIF_STATE
	item.StateMask = LVIS_SELECTED | LVIS_FOCUSED
	item.State = 0
	for i := 0; i < n; i++ {
		procSendMessageW.Call(hwnd, LVM_SETITEMSTATE, uintptr(i), uintptr(unsafe.Pointer(&item)))
	}
	if row < 0 || row >= n {
		return
	}
	item.State = LVIS_SELECTED | LVIS_FOCUSED
	procSendMessageW.Call(hwnd, LVM_SETITEMSTATE, uintptr(row), uintptr(unsafe.Pointer(&item)))
	procSendMessageW.Call(hwnd, LVM_ENSUREVISIBLE, uintptr(row), 0)
}

// ---------------------------------------------------------------------------
// 网格自绘（用 ListView LVS_OWNERDRAWFIXED 太复杂，这里用一个自定义控件实现）
// 说明：网格采用自定义窗口类 + WM_PAINT 自绘，见 grid.go
// ---------------------------------------------------------------------------
