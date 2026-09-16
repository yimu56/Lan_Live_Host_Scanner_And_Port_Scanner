package main

// Win32 原生窗口绑定：基于标准库 syscall.NewLazyDLL 加载 user32/gdi32/comctl32/shell32，
// 声明窗口创建、消息循环、控件、自绘、右键菜单所需的全部 API 与常量。
// 零外部模块依赖，仅用 Go 标准库。

import (
	"syscall"
	"unsafe"
)

// ---------------------------------------------------------------------------
// DLL 与过程
// ---------------------------------------------------------------------------

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	comctl32 = syscall.NewLazyDLL("comctl32.dll")
	shell32  = syscall.NewLazyDLL("shell32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")
)

var (
	// 窗口
	procRegisterClassExW  = user32.NewProc("RegisterClassExW")
	procCreateWindowExW   = user32.NewProc("CreateWindowExW")
	procDefWindowProcW    = user32.NewProc("DefWindowProcW")
	procGetMessageW       = user32.NewProc("GetMessageW")
	procTranslateMessage  = user32.NewProc("TranslateMessage")
	procDispatchMessageW  = user32.NewProc("DispatchMessageW")
	procPostQuitMessage   = user32.NewProc("PostQuitMessage")
	procShowWindow        = user32.NewProc("ShowWindow")
	procUpdateWindow      = user32.NewProc("UpdateWindow")
	procDestroyWindow     = user32.NewProc("DestroyWindow")
	procSetWindowTextW    = user32.NewProc("SetWindowTextW")
	procGetWindowTextW    = user32.NewProc("GetWindowTextW")
	procGetWindowTextLenW = user32.NewProc("GetWindowTextLengthW")
	procEnableWindow      = user32.NewProc("EnableWindow")
	procSetFocus          = user32.NewProc("SetFocus")
	procGetParent         = user32.NewProc("GetParent")
	procGetClientRect     = user32.NewProc("GetClientRect")
	procInvalidateRect    = user32.NewProc("InvalidateRect")
	procBeginPaint        = user32.NewProc("BeginPaint")
	procEndPaint          = user32.NewProc("EndPaint")
	procSetCursor         = user32.NewProc("SetCursor")
	procLoadCursorW       = user32.NewProc("LoadCursorW")
	procGetCursorPos      = user32.NewProc("GetCursorPos")
	procScreenToClient    = user32.NewProc("ScreenToClient")
	procClientToScreen    = user32.NewProc("ClientToScreen")
	procIsWindowVisible   = user32.NewProc("IsWindowVisible")
	procTrackMouseEvent   = user32.NewProc("TrackMouseEvent")
	procMoveWindow        = user32.NewProc("MoveWindow")

	// 消息发送
	procSendMessageW = user32.NewProc("SendMessageW")
	procPostMessageW = user32.NewProc("PostMessageW")

	// 控件（通用）
	procGetDlgItem    = user32.NewProc("GetDlgItem")
	procSetDlgItemInt = user32.NewProc("SetDlgItemInt")
	procGetDlgItemInt = user32.NewProc("GetDlgItemInt")

	// 编辑框（Edit）
	procEditLimitText = user32.NewProc("SendMessageW")

	// 列表（ListView / ListBox）
	procListBoxReset = user32.NewProc("SendMessageW")

	// 进度条
	procSendMsgProgress = user32.NewProc("SendMessageW")

	// 右键菜单
	procCreatePopupMenu = user32.NewProc("CreatePopupMenu")
	procAppendMenuW     = user32.NewProc("AppendMenuW")
	procTrackPopupMenu  = user32.NewProc("TrackPopupMenu")
	procDestroyMenu     = user32.NewProc("DestroyMenu")

	// 系统
	procGetDC     = user32.NewProc("GetDC")
	procReleaseDC = user32.NewProc("ReleaseDC")
	procFillRect  = user32.NewProc("FillRect")

	// GDI
	procCreateSolidBrush       = gdi32.NewProc("CreateSolidBrush")
	procDeleteObject           = gdi32.NewProc("DeleteObject")
	procSetTextColor           = gdi32.NewProc("SetTextColor")
	procSetBkMode              = gdi32.NewProc("SetBkMode")
	procTextOutW               = gdi32.NewProc("TextOutW")
	procCreateFontW            = gdi32.NewProc("CreateFontW")
	procSelectObject           = gdi32.NewProc("SelectObject")
	procSetBkColor             = gdi32.NewProc("SetBkColor")
	procGetTextExtentPoint32W  = gdi32.NewProc("GetTextExtentPoint32W")
	procCreateCompatibleDC     = gdi32.NewProc("CreateCompatibleDC")
	procCreateCompatibleBitmap = gdi32.NewProc("CreateCompatibleBitmap")
	procDeleteDC               = gdi32.NewProc("DeleteDC")
	procBitBlt                 = gdi32.NewProc("BitBlt")

	// shell
	procShellExecuteW = shell32.NewProc("ShellExecuteW")

	// comctl32
	procInitCommonControlsEx = comctl32.NewProc("InitCommonControlsEx")

	// 内存搬运：用于对消息参数指向的内存做"就地改写"，
	// 避免 uintptr → unsafe.Pointer 的逆向转换（go vet 的 possible misuse 告警）。
	procRtlMoveMemory = kernel32.NewProc("RtlMoveMemory")
)

// ---------------------------------------------------------------------------
// 常量
// ---------------------------------------------------------------------------

const (
	// 窗口样式
	WS_OVERLAPPEDWINDOW = 0x00CF0000
	WS_VISIBLE          = 0x10000000
	WS_CHILD            = 0x40000000
	WS_TABSTOP          = 0x00010000
	WS_BORDER           = 0x00800000
	WS_VSCROLL          = 0x00200000
	WS_HSCROLL          = 0x00100000

	// 窗口扩展样式
	WS_EX_CONTROLPARENT = 0x00010000
	WS_EX_CLIENTEDGE    = 0x00000200
	WS_EX_TOPMOST       = 0x00000008

	// 消息
	WM_DESTROY       = 0x0002
	WM_CLOSE         = 0x0010
	WM_COMMAND       = 0x0111
	WM_PAINT         = 0x000F
	WM_CREATE        = 0x0001
	WM_LBUTTONDOWN   = 0x0201
	WM_LBUTTONUP     = 0x0202
	WM_LBUTTONDBLCLK = 0x0203
	WM_RBUTTONDOWN   = 0x0204
	WM_RBUTTONUP     = 0x0205
	WM_MOUSEMOVE     = 0x0200
	WM_MOUSELEAVE    = 0x02A3
	WM_SETCURSOR     = 0x0020
	WM_CONTEXTMENU   = 0x007B
	WM_ERASEBKGND    = 0x0014
	WM_PRINT         = 0x0317
	WM_PRINTCLIENT   = 0x0318
	WM_SETFONT       = 0x0030
	WM_SIZE          = 0x0005
	WM_GETMINMAXINFO = 0x0024
	WM_USER          = 0x0400
	WM_APP           = 0x8000
	WM_SETREDRAW     = 0x000B

	// 窗口类样式
	CS_DBLCLKS = 0x0008

	// BitBlt
	SRCCOPY = 0x00CC0020

	// 鼠标光标
	IDC_ARROW = 32512
	IDC_HAND  = 32649

	// ShowWindow
	SW_SHOW       = 5
	SW_SHOWNORMAL = 1

	// 按钮样式
	BS_DEFPUSHBUTTON = 0x0001
	BS_PUSHBUTTON    = 0x0000

	// 编辑框样式
	ES_LEFT        = 0x0000
	ES_AUTOHSCROLL = 0x0080
	ES_NUMBER      = 0x2000
	ES_MULTILINE   = 0x0004
	ES_AUTOVSCROLL = 0x0040
	ES_READONLY    = 0x0800

	// 静态文本样式
	SS_LEFT        = 0x0000
	SS_CENTER      = 0x0001
	SS_RIGHT       = 0x0002
	SS_SUNKEN      = 0x1000
	SS_ETCHEDFRAME = 0x0012

	// 列表控件
	LVS_REPORT         = 0x0001
	LVS_SINGLESEL      = 0x0004
	LVS_SHOWSELALWAYS  = 0x0008
	LVS_NOCOLUMNHEADER = 0x4000
	LVS_ALIGNLEFT      = 0x0800
	LVS_OWNERDRAWFIXED = 0x0400

	// 列表消息
	LVM_FIRST                    = 0x1000
	LVM_INSERTCOLUMNW            = LVM_FIRST + 97
	LVM_SETCOLUMNW               = LVM_FIRST + 96
	LVM_SETCOLUMNWIDTH           = LVM_FIRST + 30
	LVM_INSERTITEMW              = LVM_FIRST + 77
	LVM_SETITEMW                 = LVM_FIRST + 76
	LVM_SETITEMTEXTW             = LVM_FIRST + 116
	LVM_GETITEMCOUNT             = LVM_FIRST + 4
	LVM_DELETEALLITEMS           = LVM_FIRST + 9
	LVM_GETITEMTEXTW             = LVM_FIRST + 115
	LVM_SETEXTENDEDLISTVIEWSTYLE = LVM_FIRST + 54
	LVM_GETITEMSTATE             = LVM_FIRST + 44
	LVM_GETNEXTITEM              = LVM_FIRST + 12
	LVM_GETSELECTEDCOUNT         = LVM_FIRST + 50
	LVM_SETITEMSTATE             = LVM_FIRST + 43
	LVM_ENSUREVISIBLE            = LVM_FIRST + 19

	// 列表扩展样式
	LVS_EX_FULLROWSELECT  = 0x00000020
	LVS_EX_GRIDLINES      = 0x00000001
	LVS_EX_DOUBLEBUFFER   = 0x00010000
	LVS_EX_HEADERDRAGDROP = 0x00000010

	// 列表状态掩码
	LVIS_SELECTED = 0x0002
	LVIS_FOCUSED  = 0x0001

	// 列表项结构字段
	LVIF_TEXT  = 0x0001
	LVIF_STATE = 0x0008
	LVIF_PARAM = 0x0004

	// 通用控件初始化
	ICC_LISTVIEW_CLASSES = 0x00000001
	ICC_STANDARD_CLASSES = 0x00004000
	ICC_BAR_CLASSES      = 0x00000004

	// 进度条
	PBM_SETRANGE32 = WM_USER + 1
	PBM_SETPOS     = WM_USER + 2
	PBM_SETSTEP    = WM_USER + 4
	PBM_STEPIT     = WM_USER + 5
	PBM_SETMARQUEE = WM_USER + 10
	PBS_MARQUEE    = 0x08

	// 组合框
	CBS_DROPDOWNLIST = 0x0003
	CBS_DROPDOWN     = 0x0002
	CB_ADDSTRING     = 0x0143
	CB_SETCURSEL     = 0x014E
	CB_GETCURSEL     = 0x0147
	CB_RESETCONTENT  = 0x014B

	// 静态控件子类
	STATIC            = "STATIC"
	EDIT              = "EDIT"
	BUTTON            = "BUTTON"
	LISTBOX           = "LISTBOX"
	COMBOBOX          = "COMBOBOX"
	MSCTLS_PROGRESS32 = "msctls_progress32"
	WC_LISTVIEW       = "SysListView32"

	// 颜色
	COLOR_BTNFACE       = 15
	COLOR_WINDOW        = 5
	COLOR_WINDOWTEXT    = 8
	COLOR_HIGHLIGHT     = 13
	COLOR_HIGHLIGHTTEXT = 14

	// 文本输出
	TRANSPARENT = 1
	OPAQUE      = 2

	// TrackPopupMenu
	TPM_RETURNCMD   = 0x0100
	TPM_RIGHTBUTTON = 0x0002
	TPM_NONOTIFY    = 0x0080

	// 菜单项
	MF_STRING    = 0x0000
	MF_SEPARATOR = 0x0800

	// 字体
	FW_NORMAL         = 400
	FW_BOLD           = 700
	FW_SEMIBOLD       = 600
	DEFAULT_CHARSET   = 1
	CLEARTYPE_QUALITY = 5
	DEFAULT_PITCH     = 0

	// ShellExecute
	SW_HIDE = 0
)

// ---------------------------------------------------------------------------
// 结构体
// ---------------------------------------------------------------------------

type WNDCLASSEXW struct {
	CbSize        uint32
	Style         uint32
	LpfnWndProc   uintptr
	CbClsExtra    int32
	CbWndExtra    int32
	HInstance     uintptr
	HIcon         uintptr
	HCursor       uintptr
	HbrBackground uintptr
	LpszMenuName  *uint16
	LpszClassName *uint16
	HIconSm       uintptr
}

type POINT struct {
	X int32
	Y int32
}

type RECT struct {
	Left, Top, Right, Bottom int32
}

type MSG struct {
	HWnd    uintptr
	Message uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	Pt      POINT
}

type PAINTSTRUCT struct {
	Hdc         uintptr
	FErase      int32
	RcPaint     RECT
	FRestore    int32
	FIncUpdate  int32
	RgbReserved [32]byte
}

type INITCOMMONCONTROLSEX struct {
	DwSize uint32
	DwICC  uint32
}

type LVCOLUMNW struct {
	Mask       uint32
	Fmt        int32
	Cx         int32
	PszText    *uint16
	CchTextMax int32
	ISubItem   int32
	IImage     int32
	IOrder     int32
}

type LVITEMW struct {
	Mask       uint32
	IItem      int32
	ISubItem   int32
	State      uint32
	StateMask  uint32
	PszText    *uint16
	CchTextMax int32
	IImage     int32
	LParam     uintptr
	IIndent    int32
	IGroupId   int32
	CColumns   uint32
	PuColumns  *uint32
}

type MINMAXINFO struct {
	PtReserved     POINT
	PtMaxSize      POINT
	PtMaxPosition  POINT
	PtMinTrackSize POINT
	PtMaxTrackSize POINT
}

// ---------------------------------------------------------------------------
// 辅助封装
// ---------------------------------------------------------------------------

// UTF16Ptr 从 Go 字符串得到 UTF-16 指针。
func utf16Ptr(s string) *uint16 {
	return syscall.StringToUTF16Ptr(s)
}

// lstrlenW 计算 UTF-16 长度（不包含结尾 0）。
func lstrlenW(p *uint16) int {
	n := 0
	for *p != 0 {
		n++
		p = (*uint16)(unsafe.Pointer(uintptr(unsafe.Pointer(p)) + 2))
	}
	return n
}

// utf16SliceToStr 将 UTF-16 切片转为 Go 字符串。
func utf16SliceToStr(b []uint16) string {
	return syscall.UTF16ToString(b)
}

// getClientRect 获取控件客户区尺寸。
func getClientRect(hwnd uintptr) (int32, int32) {
	var r RECT
	procGetClientRect.Call(hwnd, uintptr(unsafe.Pointer(&r)))
	return r.Right - r.Left, r.Bottom - r.Top
}

// invalidateRect 使区域失效触发重绘。
func invalidateRect(hwnd uintptr, erase bool) {
	var e uintptr
	if erase {
		e = 1
	}
	procInvalidateRect.Call(hwnd, 0, e)
}

// enableWindow 启用/禁用窗口。
func enableWindow(hwnd uintptr, enable bool) {
	var e uintptr
	if enable {
		e = 1
	}
	procEnableWindow.Call(hwnd, e)
}

// setWindowText 设置窗口/控件标题。
func setWindowText(hwnd uintptr, text string) {
	procSetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(utf16Ptr(text))))
}

// getWindowText 获取窗口/控件文本。
func getWindowText(hwnd uintptr) string {
	l, _, _ := procGetWindowTextLenW.Call(hwnd)
	if l == 0 {
		return ""
	}
	buf := make([]uint16, l+1)
	procGetWindowTextW.Call(hwnd, uintptr(unsafe.Pointer(&buf[0])), uintptr(l+1))
	return syscall.UTF16ToString(buf)
}

// getDlgItemInt 读取编辑框整数。
func getDlgItemInt(hwnd uintptr, id int, signed bool) int {
	var s uintptr
	if signed {
		s = 1
	}
	v, _, _ := procGetDlgItemInt.Call(hwnd, uintptr(id), 0, s)
	return int(int32(v))
}

// setDlgItemInt 设置编辑框整数。
func setDlgItemInt(hwnd uintptr, id int, val int) {
	procSetDlgItemInt.Call(hwnd, uintptr(id), uintptr(uint32(val)), 1)
}

// getDlgItem 获取子控件句柄。
func getDlgItem(hwnd uintptr, id int) uintptr {
	h, _, _ := procGetDlgItem.Call(hwnd, uintptr(id))
	return h
}

// sendMessage 通用发送消息。
func sendMessage(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	r, _, _ := procSendMessageW.Call(hwnd, uintptr(msg), w, l)
	return r
}

// postMessage 投递消息（异步）。
func postMessage(hwnd uintptr, msg uint32, w, l uintptr) {
	procPostMessageW.Call(hwnd, uintptr(msg), w, l)
}

// defWindowProc 调用默认窗口过程并返回结果（单返回值，适配 WndProc 签名）。
func defWindowProc(hwnd uintptr, msg uint32, w, l uintptr) uintptr {
	r, _, _ := procDefWindowProcW.Call(hwnd, uintptr(msg), w, l)
	return r
}
